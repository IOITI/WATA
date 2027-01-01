import type { IPineInput } from 'pinets'
import { describe, expect, it } from 'vitest'

import type { TaScriptSummary } from '@/lib/types'
import { OPTIONS, run } from '@/test/backtests'

import { draftOfRun, withoutAgain } from './form'
import type { BacktestDraft } from './form'
import { nameAgain, namedChanges, nameWith } from './runName'

const META = [
  { id: 'in_0', name: 'Fast length', title: 'Fast length', varId: 'fastLength', type: 'int', defval: 9, minval: 1, maxval: 50 },
  { id: 'in_1', name: 'Show', title: 'Show', varId: 'show', type: 'bool', defval: true },
] as IPineInput[]
const SCRIPTS = [{ id: '8c2df05570d5', name: 'EMA cross' }, { id: 'aaaaaaaaaaaa', name: 'Kernel VWAP' }] as TaScriptSummary[]

const before = draftOfRun(run(), OPTIONS)
const changed = (changes: Partial<BacktestDraft>) => namedChanges(before, { ...before, ...changes }, OPTIONS, META, SCRIPTS)
const rule = (changes: Partial<BacktestDraft['rule']>) => changed({ rule: { ...before.rule, ...changes } })

describe('what was changed of a run', () => {
  it('is its settings, in the order of the form, each with the value it goes to', () => {
    expect(changed({ changes: { max_profit_percent: '3', stoploss_percent: '-10', trailing_enabled: 'false', stop_fill: 'level' } })).toEqual([
      { label: 'stop-loss', value: '-10 %' },
      { label: 'take-profit', value: '3 %' },
      { label: 'trailing stop', value: 'off' },
      { label: 'stops fill at', value: 'level' },
    ])
  })

  it('is a setting put back as it is live', () => {
    const was = { ...before, changes: { stoploss_percent: '-10' } }
    expect(namedChanges(was, { ...was, changes: {} }, OPTIONS, META, SCRIPTS)).toEqual([{ label: 'stop-loss', value: '-15 %' }])
  })

  it('is its asset, its bars, and the inputs of its script', () => {
    expect(changed({ asset: 'dukascopy/us100' })).toEqual([{ label: 'on', value: 'Dukascopy us100' }])
    expect(rule({ timeframe: '90s' })).toEqual([{ label: 'bars', value: '90 s' }])
    expect(rule({ barsType: 'range', ticks: '60' })).toEqual([{ label: 'bars', value: 'Range 60' }])
    expect(rule({ inputs: { in_0: 20, in_1: false } })).toEqual([{ label: 'Fast length', value: '20' }, { label: 'Show', value: 'off' }])
    // Back at the script's own value: an input no longer asked for.
    expect(rule({ inputs: {} })).toEqual([{ label: 'Fast length', value: '9' }])
    expect(rule({ alerts: { 'Cross up': 'long' } })).toEqual([{ label: 'alerts', value: 'changed' }])
  })

  it('is another version of its script, or another script, whose inputs are its own', () => {
    expect(rule({ version: 2 })).toEqual([{ label: 'script', value: 'v2' }])
    expect(rule({ scriptId: 'aaaaaaaaaaaa', version: 3, inputs: { in_4: 7 }, alerts: { Buy: 'long' } })).toEqual([{ label: 'script', value: 'Kernel VWAP v3' }])
  })

  it('is its turbos, and the sweep it became', () => {
    expect(changed({ turbos: 'modelled' })).toEqual([{ label: 'turbos', value: 'made up' }])
    expect(changed({
      sweep: true, axes: [{ kind: 'setting', name: 'stoploss_percent', values: '-8, -10' }, { kind: 'input', name: 'in_0', values: '9, 12' }],
    })).toEqual([{ label: 'sweep', value: 'stop-loss × Fast length' }])
  })

  it('is not its days, its random entries, its name nor its tags', () => {
    expect(changed({ from: '2026-10-01', to: '2026-10-31', repetitions: '0', seed: '4', name: 'Another', tags: 'one' })).toEqual([])
  })
})

describe('the name of a run asked again', () => {
  const stop = { label: 'stop-loss', value: '-10 %' }
  const take = { label: 'take-profit', value: '3 %' }

  it('is that of the run, and what was changed of it', () => {
    expect(nameWith('Kernel VWAP', [stop, take], 80)).toBe('Kernel VWAP: stop-loss -10 %, take-profit 3 %')
  })

  it('takes the new value in place of the one the name said, and keeps the others', () => {
    expect(nameWith('Kernel VWAP: stop-loss -8 %, take-profit 3 %', [stop], 80)).toBe('Kernel VWAP: take-profit 3 %, stop-loss -10 %')
    expect(nameWith('Paper: Kernel VWAP, since 2026-10-14', [stop], 80)).toBe('Paper: Kernel VWAP, since 2026-10-14, stop-loss -10 %')
    // Two labels that begin alike are two settings.
    expect(nameWith('EMA: limit waits 30 s', [{ label: 'limit', value: '0.5 %' }], 80)).toBe('EMA: limit waits 30 s, limit 0.5 %')
  })

  it('keeps to the longest name: what it said before goes first, then the last changes are counted', () => {
    expect(nameWith('Kernel VWAP: cooldown 20 min', [stop, take], 48)).toBe('Kernel VWAP: stop-loss -10 %, take-profit 3 %')
    expect(nameWith('Kernel VWAP', [stop, take, { label: 'cooldown', value: '20 min' }], 48)).toBe('Kernel VWAP: stop-loss -10 % and 2 more')
    expect(nameWith('x'.repeat(60), [stop, take], 40)).toBe('x'.repeat(40))
  })

  it('has one "(again)" where nothing that makes another configuration was changed, however often it was asked', () => {
    const named = (name: string) => {
      const asked = run({ request: { ...run().request, name } })
      const draft = draftOfRun(asked, OPTIONS)
      return nameAgain(asked, draft, { ...draft, from: '2026-10-01' }, OPTIONS, META, SCRIPTS)
    }
    expect(named('Smoke EMA cross (again) (again) (again)')).toBe('Smoke EMA cross (again)')
    // Cut inside its last "(again)" at the longest name (80 here).
    expect(named(`${'x'.repeat(76)} (ag`)).toBe(`${'x'.repeat(76)} (again)`.slice(0, 80))
    expect(withoutAgain('Plan (a', 80)).toBe('Plan (a')
    expect(withoutAgain('(again)', 80)).toBe('(again)')
  })
})
