import { describe, expect, it } from 'vitest'

import type { BacktestDayKinds } from '@/lib/types'

import { DAY_KIND_LABELS, DAY_KINDS, dayKindName, dayKindsNote, FORMER_KINDS, SESSION_KINDS } from './dayKinds'

const HANDED: BacktestDayKinds = {
  handed: true,
  asset: 'capital/US100',
  window: 'day',
  thresholds: '0123456789ab',
  made_at: '2026-12-07T08:00:00+00:00',
  typed: 20,
  days: 20,
  current: true,
}

describe('the kinds of day a run is split by', () => {
  it('names a session’s type as the Market days page does, and leaves a former run’s words as they are', () => {
    expect(['trend_up', 'reversal', 'range', 'mixed'].map(dayKindName)).toEqual(['Trend up', 'Reversal', 'Range', 'Mixed'])
    expect(['quiet', 'normal', 'expansion'].map(dayKindName)).toEqual(['Quiet', 'Normal', 'Expansion'])
    expect(['gap_down', 'flat', 'gap_up'].map(dayKindName)).toEqual(['Gap down', 'Flat open', 'Gap up'])
    // A run made before v0.110.0, and the day's own groups: words already.
    expect(['Back and forth', 'Calm', 'No gap', 'Open rose', 'CPI'].map(dayKindName)).toEqual(['Back and forth', 'Calm', 'No gap', 'Open rose', 'CPI'])
    expect(dayKindName(null)).toBe('—')
  })

  it('offers the session’s type first, then a former run’s own groups, and names each', () => {
    expect(DAY_KINDS).toEqual(['shape', 'size', 'volatility', 'day_type', 'gap', 'us_open', 'news'])
    expect(DAY_KINDS.map((kind) => DAY_KIND_LABELS[kind])).toEqual([
      'Session shape', 'Session size', 'Day volatility', 'Kind of day', 'Opening gap', 'US open', 'Macro news',
    ])
    expect([SESSION_KINDS, FORMER_KINDS]).toEqual([['shape', 'size', 'gap'], ['volatility', 'day_type']])
  })

  it('says where the types came from, and that they are known only after the close', () => {
    const note = dayKindsNote(HANDED, false)
    expect(note?.tone).toBe('neutral')
    expect(note?.text).toBe(
      'A day’s shape, size and gap are the Market days page’s types on capital/US100, as they were when the run started. A shape and a size are known once the session is over: they say where the run earned, not when to trade.',
    )
  })

  it('says how many of its days had a type when some had none', () => {
    const note = dayKindsNote({ ...HANDED, typed: 17 }, false)
    expect(note?.tone).toBe('warning')
    expect(note?.text).toContain('17 of its 20 tested days had a type: the others are in no group')
    expect(dayKindsNote({ ...HANDED, typed: 19 }, false)?.text).toContain('the other is in no group')
    expect(dayKindsNote({ ...HANDED, typed: 0, days: 1 }, false)?.text).toContain('0 of its 1 tested day had a type')
  })

  it('warns of a run typed with other thresholds than today’s, and not when that cannot be told', () => {
    const other = dayKindsNote({ ...HANDED, current: false }, false)
    expect(other?.tone).toBe('warning')
    expect(other?.text).toContain('Sessions are typed with other thresholds or windows today')
    expect(other?.text).toContain('Make the run again')
    expect(dayKindsNote({ ...HANDED, current: null }, false)?.tone).toBe('neutral')
  })

  it('says of a run made without the types, and of one made before them, what its groups are', () => {
    expect(dayKindsNote({ handed: false }, false)).toEqual({
      tone: 'warning',
      text: 'This run was made without the sessions’ types (from the command line, or while none could be read): its days have no shape and no size.',
    })
    const former = dayKindsNote(null, true)
    expect(former?.tone).toBe('warning')
    expect(former?.text).toContain('made before v0.110.0')
    expect(former?.text).toContain('not the Market days page’s types')
    // An admin of before says nothing of them, and the run has no group of its own: nothing to say.
    expect(dayKindsNote(undefined, false)).toBeNull()
  })
})
