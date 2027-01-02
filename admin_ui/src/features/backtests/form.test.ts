import type { IPineInput } from 'pinets'
import { describe, expect, it } from 'vitest'

import type { BacktestCoverage, BacktestCoverageDay, DataAsset, TaRule, TaScriptSummary } from '@/lib/types'
import { FIELDS, OPTIONS, PAPER_RULE, paperReport, run } from '@/test/backtests'

import {
  axisValues,
  backtestProblems,
  changesOf,
  draftBars,
  draftOfRun,
  fieldError,
  fieldValue,
  fittedPeriod,
  newBacktestDraft,
  parseAsset,
  periodDays,
  periodLabel,
  periodPresets,
  rangeHint,
  recordedPeriod,
  requestOf,
  sweepCells,
  tagsOf,
  tradableDays,
  walkForwardChoices,
  windowsOf,
  withRecordedDays,
  withRule,
} from './form'
import type { BacktestDraft } from './form'

const SCRIPT: TaScriptSummary = {
  id: '8c2df05570d5',
  name: 'EMA cross',
  kind: 'indicator',
  description: '',
  pine_version: 6,
  library_name: null,
  imports: [],
  version: 1,
  versions: [{ number: 1, saved_at: '2026-10-19T10:00:00+00:00', size: 300, sha256: 'x' }],
  created_at: '2026-10-19T10:00:00+00:00',
  updated_at: '2026-10-19T10:00:00+00:00',
}

const META = [
  { id: 'in_0', name: 'Fast length', title: 'Fast length', varId: 'fastLength', type: 'int', defval: 9, minval: 1, maxval: 50 },
  { id: 'in_1', name: 'Show', title: 'Show', varId: 'show', type: 'bool', defval: true },
] as IPineInput[]

const RULE: TaRule = {
  id: 'r00000000001',
  name: 'EMA cross on US100',
  asset: { provider: 'capital', key: 'US100' },
  side: 'ask',
  bars: { type: 'range', ticks: 40 },
  script: { id: SCRIPT.id, version: 1, sha256: 'x' },
  libraries: [],
  inputs: [{ id: 'in_0', var: 'fastLength', title: 'Fast length', value: 12 }],
  alerts: [{ title: 'Cross up', action: 'long' }, { title: 'Cross down', action: 'short' }],
  alert_calls: 'ignore',
  confidence_plot: null,
  indice: 'us100',
  mode: 'shadow',
  created_at: '2026-10-19T10:00:00+00:00',
  updated_at: '2026-10-19T10:00:00+00:00',
  mode_changed_at: '2026-10-19T10:00:00+00:00',
  script_name: 'EMA cross',
  latest: { script: 1, libraries: {} },
}

const PERIOD = { from: '2026-10-14', to: '2026-10-16' }

/** A draft that can be sent: the EMA cross on Capital.com's US100, its two alerts mapped. */
function ready(changes: Partial<BacktestDraft> = {}): BacktestDraft {
  const draft = newBacktestDraft(OPTIONS, SCRIPT, 'capital/US100', PERIOD)
  return { ...draft, rule: { ...draft.rule, alerts: { 'Cross up': 'long', 'Cross down': 'short' } }, ...changes }
}

describe('the asset', () => {
  it('reads a provider and its key, the key may hold a slash', () => {
    expect(parseAsset('capital/US100')).toEqual({ provider: 'capital', key: 'US100' })
    expect(parseAsset('dukascopy/a/b')).toEqual({ provider: 'dukascopy', key: 'a/b' })
    expect(parseAsset('saxo/12')).toEqual({ provider: 'saxo', key: '12' })
    expect(parseAsset('yahoo/NDX')).toBeNull()
    expect(parseAsset('capital/')).toBeNull()
  })

  it('says what a range is in the points of the asset, whose tick is its own', () => {
    expect(rangeHint('60', 0.1)).toBe('R60 is 6 points on this asset, whose tick is 0.1 (a point is R10).')
    expect(rangeHint('600', 0.001)).toBe('R600 is 0.6 points on this asset, whose tick is 0.001 (a point is R1000).')
    expect(rangeHint('100', 0.01)).toBe('R100 is 1 point on this asset, whose tick is 0.01 (a point is R100).')
    expect(rangeHint('100000', 0.1)).toBe('R100000 is 10,000 points on this asset, whose tick is 0.1 (a point is R10).')
    expect(rangeHint('60', null)).toBeNull()
    expect(rangeHint('60', undefined)).toBeNull()
    expect(rangeHint('', 0.1)).toBeNull()
    expect(rangeHint('1.5', 0.1)).toBeNull()
  })
})

describe('a new draft', () => {
  it('starts from the defaults the server gives', () => {
    const draft = newBacktestDraft(OPTIONS, SCRIPT, 'capital/US100', PERIOD)
    expect(draft).toMatchObject({
      from: '2026-10-14', to: '2026-10-16', indice: 'us100', sourceKind: 'pine', asset: 'capital/US100',
      repetitions: '100', seed: '1', sweep: false, heldOut: '0.3', changes: {},
    })
    expect(draft.rule.scriptId).toBe(SCRIPT.id)
    expect(draft.rule.name).toBe('')
  })

  it('takes a signal rule\'s script, asset, bars, inputs and alerts', () => {
    const draft = withRule(newBacktestDraft(OPTIONS, undefined, 'dukascopy/us100', PERIOD), RULE)
    expect(draft.asset).toBe('capital/US100')
    expect(draft.fromRule).toEqual({ id: RULE.id, name: RULE.name })
    expect(draft.rule).toMatchObject({ scriptId: SCRIPT.id, side: 'ask', barsType: 'range', ticks: '40', inputs: { in_0: 12 } })
    expect(draft.rule.alerts).toEqual({ 'Cross up': 'long', 'Cross down': 'short' })
    expect(draftBars(draft)).toEqual({ type: 'range', ticks: 40 })
  })

  it('replays a rule on its own days of history, or on the engine\'s', () => {
    const typed = { ...newBacktestDraft(OPTIONS, undefined, 'capital/US100', PERIOD), changes: { history_days: '3', stoploss_percent: '-8' } }

    expect(withRule(typed, { ...RULE, history_days: 0 }).changes).toEqual({ history_days: '0', stoploss_percent: '-8' })
    expect(withRule(typed, RULE).changes).toEqual({ stoploss_percent: '-8' })
  })

  it('asks for bars of a length typed as Pine names it', () => {
    const draft = newBacktestDraft(OPTIONS, SCRIPT, 'capital/US100', PERIOD)
    const typed = (timeframe: string) => draftBars({ ...draft, rule: { ...draft.rule, barsType: 'time', timeframe } })

    expect(typed('45S')).toEqual({ type: 'time', timeframe: '45S' })
    expect(typed('90s')).toEqual({ type: 'time', timeframe: '90S' })
    expect(typed('2 min')).toEqual({ type: 'time', timeframe: '2' })
    expect(typed('1h')).toEqual({ type: 'time', timeframe: '60' })
  })

  it('takes back what a run was asked, to be asked again', () => {
    const before = run({ request: { ...run().request, changes: { stoploss_percent: -10 }, tags: ['ema', 'october'] } })
    const draft = draftOfRun(before, OPTIONS)
    expect(draft).toMatchObject({
      // Named by what is changed of it (runName.ts), until a name is typed.
      name: null, tags: 'ema, october', changes: { stoploss_percent: '-10' }, repetitions: '20', seed: '1',
      sourceKind: 'pine', asset: 'capital/US100',
    })
    expect(draft.rule).toMatchObject({ scriptId: '8c2df05570d5', version: 1, inputs: { in_0: 12 }, timeframe: '1', barsType: 'time' })
    expect(draft.rule.alerts).toEqual({ 'Cross up': 'long', 'Cross down': 'short' })
  })

  it('takes back a replay of the journal with the asset its days were drawn on', () => {
    const journal = run({
      request: {
        ...run().request,
        source: { kind: 'journal', signals: 40, entries: 31 },
        chart: { asset: { provider: 'dukascopy', key: 'us100' }, side: 'bid', bars: { type: 'time', timeframe: '5' } },
        sweep: { axes: [{ kind: 'setting', name: 'stoploss_percent', values: [-10, -15] }], held_out: 0.25, walk_forward: { train_days: 15, test_days: 5 } },
      },
    })
    const draft = draftOfRun(journal, OPTIONS)
    expect(draft).toMatchObject({ sourceKind: 'journal', asset: 'dukascopy/us100', sweep: true, heldOut: '0.25', walkForward: '15/5' })
    expect(draft.rule.timeframe).toBe('5')
    expect(draft.axes).toEqual([{ kind: 'setting', name: 'stoploss_percent', values: '-10, -15' }])
  })
})

describe('the signals a rule raised', () => {
  it('takes back a paper report as a run of the same signals, to be changed and asked again', () => {
    const draft = draftOfRun(paperReport(), OPTIONS)

    expect(draft).toMatchObject({
      sourceKind: 'ta_signals', fromRule: PAPER_RULE, asset: 'capital/US100', repetitions: '0',
    })
    expect(draft.rule).toMatchObject({ barsType: 'time', timeframe: '1', side: 'bid' })
    expect(backtestProblems(draft, OPTIONS, null)).toEqual([])
  })

  it('sends the rule it reads them for, and the chart its days are drawn on', () => {
    const body = requestOf(draftOfRun(paperReport(), OPTIONS), OPTIONS, null)

    expect(body.source).toEqual({ kind: 'ta_signals', rule: PAPER_RULE })
    expect(body.chart).toEqual({ asset: { provider: 'capital', key: 'US100' }, side: 'bid', bars: { type: 'time', timeframe: '1' } })
    // Never a paper run of its own: an ordinary run, in the list.
    expect(body).not.toHaveProperty('paper')
  })

  it('takes a rule chosen for its signals with its asset, bars and indice, and no history of the engine', () => {
    const draft = withRule({ ...ready({ changes: { history_days: '3' } }), sourceKind: 'ta_signals' }, { ...RULE, history_days: 5 })

    expect(draft).toMatchObject({ sourceKind: 'ta_signals', fromRule: { id: RULE.id, name: RULE.name }, asset: 'capital/US100', indice: 'us100' })
    expect(draft.rule).toMatchObject({ barsType: 'range', ticks: '40', side: 'ask' })
    expect(draft.changes).toEqual({})
  })

  it('needs its rule, and has no script inputs to sweep', () => {
    const draft = { ...ready(), sourceKind: 'ta_signals' as const, fromRule: null }

    expect(backtestProblems(draft, OPTIONS, null)).toContain('Choose the rule whose signals are traded.')
    const sweep = { ...draft, fromRule: PAPER_RULE, sweep: true, axes: [{ kind: 'input' as const, name: 'in_0', values: '9, 12' }] }
    expect(backtestProblems(sweep, OPTIONS, META)).toContain('The signals a rule raised have no script inputs to try: its script is not run again.')
  })
})

describe('a setting as typed', () => {
  const field = (name: string) => FIELDS.find((entry) => entry.name === name)!

  it('reads each kind of setting', () => {
    expect(fieldValue(field('stoploss_percent'), ' -12.5 ')).toBe(-12.5)
    expect(fieldValue(field('max_trades_per_day'), '2.5')).toBeNull()
    expect(fieldValue(field('max_trades_per_day'), '')).toBeNull()
    expect(fieldValue(field('close_position_time'), '21:30')).toBe('21:30')
    expect(fieldValue(field('close_position_time'), '25:00')).toBeNull()
    expect(fieldValue(field('trailing_enabled'), 'false')).toBe(false)
    expect(fieldValue(field('stop_fill'), 'level')).toBe('level')
    expect(fieldValue(field('stop_fill'), 'best')).toBeNull()
  })

  it('says why a value cannot be used', () => {
    expect(fieldError(field('stoploss_percent'), '-150')).toBe('-100 at least.')
    expect(fieldError(field('stoploss_percent'), '5')).toBe('-0.1 at most.')
    expect(fieldError(field('stoploss_percent'), 'ten')).toBe('A number.')
    expect(fieldError(field('max_trades_per_day'), '1.5')).toBe('A whole number.')
    expect(fieldError(field('close_position_time'), '9h')).toBe('A time of day, HH:MM.')
    expect(fieldError(field('stop_fill'), 'x')).toBe('One of worst, level.')
    expect(fieldError(field('stoploss_percent'), '-10')).toBeNull()
  })

  it('sends only what differs from the live value', () => {
    const draft = ready({ changes: { stoploss_percent: '-15', day_profit_target: '2', trailing_enabled: 'false', unknown: '3' } })
    expect(changesOf(draft, FIELDS)).toEqual({ day_profit_target: 2, trailing_enabled: false })
  })
})

describe('a sweep\'s axes', () => {
  it('reads the values of a setting, on and off included', () => {
    expect(axisValues({ kind: 'setting', name: 'stoploss_percent', values: '-5, -10,-15' }, FIELDS, null, 12)).toEqual({ values: [-5, -10, -15] })
    expect(axisValues({ kind: 'setting', name: 'trailing_enabled', values: 'on, off' }, FIELDS, null, 12)).toEqual({ values: [true, false] })
  })

  it('says what is wrong with them', () => {
    const setting = (values: string, most = 12) => axisValues({ kind: 'setting', name: 'stoploss_percent', values }, FIELDS, null, most)
    expect(setting('-5')).toEqual({ error: 'Two values at least, separated by commas.' })
    expect(setting('-5, -6, -7', 2)).toEqual({ error: '2 values at most.' })
    expect(setting('-5, -5')).toEqual({ error: 'Each value once.' })
    expect(setting('-5, 4')).toEqual({ error: '4: -0.1 at most.' })
    expect(axisValues({ kind: 'setting', name: '', values: '1, 2' }, FIELDS, null, 12)).toEqual({ error: 'Choose a setting.' })
  })

  it('reads the values of a script input by its type and bounds', () => {
    expect(axisValues({ kind: 'input', name: 'in_0', values: '8, 12' }, FIELDS, META, 12)).toEqual({ values: [8, 12] })
    expect(axisValues({ kind: 'input', name: 'in_0', values: '8, 80' }, FIELDS, META, 12)).toEqual({ error: '80: not a value of this input.' })
    expect(axisValues({ kind: 'input', name: 'in_1', values: 'true, false' }, FIELDS, META, 12)).toEqual({ values: [true, false] })
    expect(axisValues({ kind: 'input', name: 'in_9', values: '1, 2' }, FIELDS, META, 12)).toEqual({ error: 'Choose an input of the script.' })
  })

  it('counts the combinations', () => {
    expect(sweepCells([{ values: [1, 2, 3] }, { values: [1, 2] }])).toBe(6)
    expect(sweepCells([])).toBe(0)
  })

  it('asks for a walk-forward by its windows, the one of a run asked again among them', () => {
    expect(windowsOf('10/5')).toEqual({ train_days: 10, test_days: 5 })
    expect(windowsOf('')).toBeNull()
    expect(windowsOf('10/0')).toBeNull()
    expect(walkForwardChoices('').map((choice) => choice.value)).toEqual(['', '5/1', '10/5', '20/5', '40/10'])
    expect(walkForwardChoices('15/5').at(-1)).toEqual({ value: '15/5', label: 'choose on 15 days, keep 5' })
  })
})

describe('the period', () => {
  const span = (key: string, today: string) => {
    const preset = periodPresets(today).find((entry) => entry.key === key)!
    return [preset.from, preset.to]
  }

  it('offers quick ranges that end today, but last month', () => {
    expect(periodPresets('2026-10-30').map((preset) => [preset.label, preset.from, preset.to])).toEqual([
      ['Last 7 days', '2026-10-24', '2026-10-30'],
      ['Last 30 days', '2026-10-01', '2026-10-30'],
      ['This month', '2026-10-01', '2026-10-30'],
      ['Last month', '2026-09-01', '2026-09-30'],
      ['Last 3 months', '2026-07-31', '2026-10-30'],
      ['Last 6 months', '2026-05-01', '2026-10-30'],
      ['Last 12 months', '2025-10-31', '2026-10-30'],
      ['Last 2 years', '2024-10-31', '2026-10-30'],
    ])
  })

  it('offers every day recorded first, once they are known', () => {
    expect(periodPresets('2026-10-30', { from: '2026-10-13', to: '2026-10-29' })[0]).toEqual({
      key: 'recorded', label: 'All the recorded days', from: '2026-10-13', to: '2026-10-29',
    })
  })

  it('counts months back from the end of a shorter month, and across years', () => {
    expect(span('last-3-months', '2026-05-31')).toEqual(['2026-03-01', '2026-05-31'])
    expect(span('last-month', '2026-03-31')).toEqual(['2026-02-01', '2026-02-28'])
    expect(span('last-month', '2026-01-15')).toEqual(['2025-12-01', '2025-12-31'])
    expect(span('last-3-months', '2026-01-15')).toEqual(['2025-10-16', '2026-01-15'])
    expect(span('last-12-months', '2024-02-29')).toEqual(['2023-03-01', '2024-02-29'])
  })

  it('keeps three months to a run on recorded turbos (92 days), and two years to one on made-up turbos (731)', () => {
    for (let day = Date.UTC(2023, 0, 1); day < Date.UTC(2027, 0, 1); day += 86_400_000) {
      const today = new Date(day).toISOString().slice(0, 10)
      const [from, to] = span('last-3-months', today)
      expect(periodDays(from, to)).toBeLessThanOrEqual(92)
      const [fromYears, toYears] = span('last-2-years', today)
      expect(periodDays(fromYears, toYears)).toBeLessThanOrEqual(731)
    }
  })

  it('says a span without the years of the current one, and with them otherwise', () => {
    expect(periodLabel('2026-10-13', '2026-10-30', '2026-10-30')).toBe('13 Oct – 30 Oct')
    expect(periodLabel('2025-10-31', '2026-10-30', '2026-10-30')).toBe('31 Oct 2025 – 30 Oct 2026')
  })

  const recorded = (day: string, turbos: number, bars: number | null = 5_000): BacktestCoverageDay => ({
    day, turbos: { long: turbos, short: turbos }, first: null, last: null, recorded_minutes: 0, asset_bars: bars, signals: null,
  })
  const coverage = (days: BacktestCoverageDay[]): BacktestCoverage => ({ days, database: true, timezone: 'Europe/Paris' })

  it('is fitted to its first and last days with turbos and bars recorded, the days between kept', () => {
    const days = [
      recorded('2026-10-08', 0, 0),
      recorded('2026-10-09', 3, 0),
      recorded('2026-10-12', 3),
      recorded('2026-10-13', 0, 0),
      recorded('2026-10-14', 3),
      recorded('2026-10-15', 0, 4_000),
      recorded('2026-10-17', 0, 0),
    ]
    expect(fittedPeriod(coverage(days), '2026-10-08', '2026-10-18')).toEqual({ from: '2026-10-12', to: '2026-10-14' })
    // A strategy on no asset (the signals received) needs the turbos alone.
    expect(fittedPeriod(coverage([recorded('2026-10-12', 0, null), recorded('2026-10-13', 2, null)]), '2026-10-12', '2026-10-13'))
      .toEqual({ from: '2026-10-13', to: '2026-10-13' })
  })

  const kept = (changes: Partial<DataAsset>) => ({ provider: 'saxo', role: 'turbo', indice: 'us100', ref: 'saxo/5', first_t: null, last_t: null, ...changes }) as DataAsset
  const moment = (iso: string) => Date.parse(iso) / 1000
  const US100 = kept({ provider: 'capital', role: 'underlying', ref: 'capital/US100', first_t: moment('2026-10-10T08:00:00Z'), last_t: moment('2026-12-15T20:59:50Z') })
  const TURBOS = [
    // Recorded from a quarter past midnight of the 13th in Paris, which is the 12th in UTC.
    kept({ first_t: moment('2026-10-12T22:15:00Z'), last_t: moment('2026-10-20T19:59:00Z') }),
    kept({ ref: 'saxo/9', first_t: moment('2026-11-02T08:00:00Z'), last_t: moment('2026-12-16T20:00:00Z') }),
  ]
  const on = { asset: 'capital/US100', indice: 'us100' }

  it('is every day that both the turbos and the asset were recorded, in the days of the backtests', () => {
    expect(recordedPeriod([US100, ...TURBOS], on, 'Europe/Paris', 365)).toEqual({ from: '2026-10-13', to: '2026-12-15' })
    // More days than a run may have: the newest.
    expect(recordedPeriod([US100, ...TURBOS], on, 'Europe/Paris', 30)).toEqual({ from: '2026-11-16', to: '2026-12-15' })
    // A history says its days itself.
    const history = kept({ provider: 'dukascopy', role: 'underlying', ref: 'dukascopy/us100', first_day: '2024-01-02', last_day: '2026-11-30' })
    expect(recordedPeriod([history, ...TURBOS], { ...on, asset: 'dukascopy/us100' }, 'Europe/Paris', 365)).toEqual({ from: '2026-10-13', to: '2026-11-30' })
  })

  it('has no day recorded without turbos of the index, without the asset, nor where the two never meet', () => {
    expect(recordedPeriod([US100], on, 'Europe/Paris', 365)).toBeNull()
    expect(recordedPeriod([US100, ...TURBOS], { ...on, indice: 'ger40' }, 'Europe/Paris', 365)).toBeNull()
    expect(recordedPeriod(TURBOS, on, 'Europe/Paris', 365)).toBeNull()
    const before = { ...US100, last_t: moment('2026-10-11T20:00:00Z') }
    expect(recordedPeriod([before, ...TURBOS], on, 'Europe/Paris', 365)).toBeNull()
  })

  it('goes on being every day recorded as the asset changes, until other days are chosen', () => {
    const days: Record<string, { from: string; to: string }> = {
      'capital/US100': { from: '2026-10-13', to: '2026-12-15' }, 'dukascopy/us100': { from: '2026-10-13', to: '2026-11-30' },
    }
    const recordedOf = ({ asset }: BacktestDraft) => days[asset] ?? null
    const all = ready(days['capital/US100'])
    expect(withRecordedDays(all, { ...all, asset: 'dukascopy/us100' }, recordedOf)).toMatchObject(days['dukascopy/us100'])
    // None known of the asset chosen: the days stay as they are.
    expect(withRecordedDays(all, { ...all, asset: 'saxo/1' }, recordedOf)).toMatchObject(days['capital/US100'])
    const chosen = ready(PERIOD)
    expect(withRecordedDays(chosen, { ...chosen, asset: 'dukascopy/us100' }, recordedOf)).toMatchObject(PERIOD)
  })

  it('is set against the days a result needs to be believed', () => {
    expect(tradableDays(3, 7)).toEqual({ enough: false, text: '3 days of the 7 can be traded: too few to believe a result, which takes 20.' })
    expect(tradableDays(1, 1).text).toBe('1 day of the 1 can be traded: too few to believe a result, which takes 20.')
    expect(tradableDays(20, 28)).toEqual({ enough: true, text: '20 days of the 28 can be traded: enough to believe a result, which takes 20.' })
  })

  it('is not fitted when it already is, when none of its days can be traded, nor to days outside it', () => {
    const days = [recorded('2026-10-12', 3), recorded('2026-10-13', 0, 0), recorded('2026-10-14', 3)]
    expect(fittedPeriod(coverage(days), '2026-10-12', '2026-10-14')).toBeNull()
    expect(fittedPeriod(coverage([recorded('2026-10-12', 0, 0)]), '2026-10-12', '2026-10-12')).toBeNull()
    expect(fittedPeriod(coverage(days), '2026-10-20', '2026-10-26')).toBeNull()
  })
})

describe('what stops a draft', () => {
  it('lets a whole draft through', () => {
    expect(backtestProblems(ready(), OPTIONS, META)).toEqual([])
  })

  it('wants a period, in order, and not too long', () => {
    expect(backtestProblems(ready({ from: '' }), OPTIONS, META)).toEqual(['Choose the period.'])
    expect(backtestProblems(ready({ from: '2026-10-16', to: '2026-10-14' }), OPTIONS, META)).toEqual(['The period ends before it starts.'])
    expect(backtestProblems(ready({ from: '2026-01-01', to: '2026-10-14' }), OPTIONS, META)).toEqual(['A period of 92 days at most.'])
    expect(periodDays('2026-10-14', '2026-10-16')).toBe(3)
  })

  it('wants an asset, range bars of a sensible size, a script and an alert made a signal', () => {
    const base = ready()
    expect(backtestProblems({ ...base, asset: '' }, OPTIONS, META)).toEqual(['Choose the asset.'])
    expect(backtestProblems({ ...base, rule: { ...base.rule, barsType: 'range', ticks: '0' } }, OPTIONS, META)).toEqual([
      'Range bars are 1 to 100000 ticks.',
    ])
    expect(backtestProblems({ ...base, rule: { ...base.rule, scriptId: '' } }, OPTIONS, META)).toEqual(['Choose the script.'])
    expect(backtestProblems({ ...base, rule: { ...base.rule, alerts: { 'Cross up': 'ignore' } } }, OPTIONS, META)).toEqual([
      'Make at least one alert of the script a signal.',
    ])
    // The messages of alert() calls may be the signals instead.
    expect(backtestProblems({ ...base, rule: { ...base.rule, alerts: {}, alertCalls: 'message' } }, OPTIONS, META)).toEqual([])
    // A replay of the journal has no script.
    expect(backtestProblems({ ...base, sourceKind: 'journal', rule: { ...base.rule, scriptId: '', alerts: {} } }, OPTIONS, META)).toEqual([])
  })

  it('wants bars of a length WATA makes, from ten seconds to a day', () => {
    const base = ready()
    const length = (timeframe: string) => backtestProblems({ ...base, rule: { ...base.rule, barsType: 'time', timeframe } }, OPTIONS, META)

    expect(length('45S')).toEqual([])
    expect(length('90s')).toEqual([])
    for (const wrong of ['5s', '2d', 'soon', '']) {
      expect(length(wrong)).toEqual(['Bars of 10 seconds to a day: write their length as 45s, 90s or 2m.'])
    }
  })

  it('names the setting typed wrong', () => {
    expect(backtestProblems(ready({ changes: { stoploss_percent: '3' } }), OPTIONS, META)).toEqual(['Stop-loss: -0.1 at most.'])
  })

  it('checks the random entries, or the sweep', () => {
    expect(backtestProblems(ready({ repetitions: '501' }), OPTIONS, META)).toEqual(['0 to 500 repetitions with entries at random.'])
    expect(backtestProblems(ready({ seed: '-1' }), OPTIONS, META)).toEqual(['The seed is a whole number.'])
    expect(backtestProblems(ready({ sweep: true }), OPTIONS, META)).toEqual(['A sweep tries the values of one or two settings.'])
    const big = ready({
      sweep: true,
      heldOut: '0.9',
      axes: [
        { kind: 'setting', name: 'stoploss_percent', values: '-1, -2, -3, -4, -5, -6, -7, -8, -9' },
        { kind: 'setting', name: 'day_profit_target', values: '1, 2, 3, 4, 5, 6, 7, 8' },
      ],
    })
    expect(backtestProblems(big, OPTIONS, META)).toEqual(['72 combinations: 64 at most.', 'The days held out are 10% to 50% of them.'])
    const journal = ready({ sweep: true, sourceKind: 'journal', axes: [{ kind: 'input', name: 'in_0', values: '8, 12' }] })
    expect(backtestProblems(journal, OPTIONS, META)).toEqual(['A replay of the journal has no script inputs to try.'])
  })
})

describe('the request', () => {
  it('sends a script with the inputs that differ from its defaults', () => {
    const draft = ready({ name: '  EMA 12 ', tags: 'ema, ema, october', changes: { stoploss_percent: '-10' } })
    draft.rule = { ...draft.rule, inputs: { in_0: 12, in_1: true } }
    expect(requestOf(draft, OPTIONS, META)).toEqual({
      name: 'EMA 12',
      tags: ['ema', 'october'],
      from: '2026-10-14',
      to: '2026-10-16',
      indice: 'us100',
      source: {
        kind: 'pine',
        script: { id: SCRIPT.id, version: 1 },
        asset: { provider: 'capital', key: 'US100' },
        side: 'bid',
        bars: { type: 'time', timeframe: '1' },
        inputs: [{ id: 'in_0', var: 'fastLength', title: 'Fast length', value: 12 }],
        alerts: [{ title: 'Cross up', action: 'long' }, { title: 'Cross down', action: 'short' }],
        alert_calls: 'ignore',
        confidence_plot: null,
        from_rule: null,
      },
      changes: { stoploss_percent: -10 },
      baseline: { repetitions: 100, seed: 1 },
    })
  })

  it('sends a replay of the journal with the chart its days are drawn on, and a sweep without random entries', () => {
    const draft = ready({
      sourceKind: 'journal',
      asset: 'dukascopy/us100',
      sweep: true,
      axes: [{ kind: 'setting', name: 'stoploss_percent', values: '-10, -15' }],
      walkForward: '10/5',
    })
    const body = requestOf(draft, OPTIONS, META)
    expect(body.source).toEqual({ kind: 'journal' })
    expect(body.chart).toEqual({ asset: { provider: 'dukascopy', key: 'us100' }, side: 'bid', bars: { type: 'time', timeframe: '1' } })
    expect(body.sweep).toEqual({
      axes: [{ kind: 'setting', name: 'stoploss_percent', values: [-10, -15] }],
      held_out: 0.3,
      walk_forward: { train_days: 10, test_days: 5 },
    })
    expect(body.baseline).toBeUndefined()
    expect(body.name).toBeUndefined()
  })

  it('keeps each tag once', () => {
    expect(tagsOf(' a, b ,, a')).toEqual(['a', 'b'])
  })
})
