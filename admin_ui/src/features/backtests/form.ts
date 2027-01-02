import { formatDay } from 'ioiti-ui'
import type { IPineInput } from 'pinets'

import { assetKeywords } from '@/features/data/assets'
import { todayIn } from '@/features/prices/chartData'
import { timeframeOf } from '@/features/ta/engine/timeframes'
import { draftOfRule, inputValueOf, MAX_RANGE_TICKS, newDraft, ruleFields } from '@/features/ta/signals/ruleModel'
import type { RuleDraft } from '@/features/ta/signals/ruleModel'
import { typedPercent } from '@/lib/percent'
import type {
  BacktestAsset,
  BacktestCoverage,
  BacktestCoverageDay,
  BacktestField,
  BacktestOptions,
  BacktestRequestBody,
  BacktestRun,
  BacktestSweepAxis,
  BacktestTurbos,
  BacktestWindows,
  BacktestValue,
  DataAsset,
  TaRule,
  TaRuleBars,
  TaScriptSummary,
} from '@/lib/types'

import { PROVIDER_LABEL } from './model'
import { MUST_BE_SAID, ruleProblems, settingShown } from './ownRules'
import { MIN_DAYS } from './verdict'

/**
 * The form of a new backtest, as plain data: what it holds while it is
 * filled in, what stops it from being sent, and the request it becomes.
 * Tested without a page.
 */

/** A Pine script run again, the signals WATA received, or those a rule raised as the TA engine journaled them. */
export type SourceKind = 'pine' | 'journal' | 'ta_signals'

export interface AxisDraft {
  kind: 'setting' | 'input'
  name: string
  /** The values as typed: "8, 12, 15". */
  values: string
}

export interface BacktestDraft {
  /** As it was typed; null until then for a run asked again, which is named by its changes (runName.ts). */
  name: string | null
  tags: string
  from: string
  to: string
  indice: string
  sourceKind: SourceKind
  /** The asset the script runs on, or the replay's days are drawn on: "capital/US100". */
  asset: string
  /** The script, its inputs and what its alerts become, as a signal rule holds them; its price side and bars. */
  rule: RuleDraft
  fromRule: { id: string; name: string } | null
  /** What the run changes of the live settings, as typed. */
  changes: Record<string, string>
  repetitions: string
  seed: string
  sweep: boolean
  axes: AxisDraft[]
  heldOut: string
  /** "TRAIN/TEST" days of a walk-forward's windows, or nothing. */
  walkForward: string
  /** The turbos traded: those the price recorder kept, or made up from the index. */
  turbos: BacktestTurbos
}

/** The days a period may have: more on turbos made up from the index. */
export function periodLimit(draft: Pick<BacktestDraft, 'turbos'>, options: BacktestOptions): number {
  return draft.turbos === 'modelled' ? (options.limits.modelled_period_days ?? options.limits.period_days) : options.limits.period_days
}

export function parseAsset(text: string): BacktestAsset | null {
  const [provider, ...rest] = text.split('/')
  const key = rest.join('/')
  if (!key || !['capital', 'dukascopy', 'saxo'].includes(provider)) return null
  return { provider: provider as BacktestAsset['provider'], key }
}

export function assetRef(asset: BacktestAsset): string {
  return `${asset.provider}/${asset.key}`
}

/** The assets a strategy can run on: Capital.com's, Dukascopy's histories, and the indices the recorder kept. */
export function strategyAssets(assets: readonly DataAsset[]): { value: string; label: string; keywords: string[] }[] {
  return assets
    .filter((asset) => asset.provider !== 'saxo' || asset.role === 'underlying')
    .map((asset) => ({
      value: asset.ref,
      label: `${PROVIDER_LABEL[asset.provider as keyof typeof PROVIDER_LABEL] ?? asset.provider} · ${asset.description ?? asset.symbol ?? asset.key}`,
      keywords: assetKeywords(asset),
    }))
}

/**
 * What a range of `ticks` steps of the price is on an asset whose tick is `tick`: R60 is 6 points
 * on Capital.com's US100 (0.1) and 0.06 on Dukascopy's (0.001), where 6 points are R6000.
 */
export function rangeHint(ticks: string, tick: number | null | undefined): string | null {
  const count = Number(ticks)
  if (!tick || !Number.isInteger(count) || count < 1) return null
  const decimals = Math.max(0, Math.round(-Math.log10(tick)))
  const points = Number((count * tick).toFixed(decimals))
  const shown = points.toLocaleString('en-GB', { maximumFractionDigits: decimals })
  return `R${count} is ${shown} point${points === 1 ? '' : 's'} on this asset, whose tick is ${tick} (a point is R${10 ** decimals}).`
}

export function newBacktestDraft(
  options: BacktestOptions,
  script: TaScriptSummary | undefined,
  asset: string,
  period: { from: string; to: string },
): BacktestDraft {
  const rule = newDraft(script, undefined, options.indices)
  return {
    name: '',
    tags: '',
    from: period.from,
    to: period.to,
    indice: options.indices[0] ?? 'us100',
    sourceKind: 'pine',
    asset,
    rule: { ...rule, name: '' },
    fromRule: null,
    changes: {},
    repetitions: String(options.baseline.repetitions),
    seed: String(options.baseline.seed),
    sweep: false,
    axes: [],
    heldOut: String(options.sweep.held_out),
    walkForward: '',
    turbos: 'recorded',
  }
}

/**
 * A draft filled from a signal rule: its script, asset, bars, inputs and alerts. Of the signals it raised (the
 * source chosen already), its asset, bars and indice: what it raised is read, no script is run again.
 */
export function withRule(draft: BacktestDraft, rule: TaRule): BacktestDraft {
  // Replayed as the engine runs it: on the rule's own days of history, or the engine's.
  const { history_days: _, ...changes } = draft.changes
  const chosen = { ...draft, asset: assetRef(rule.asset), indice: rule.indice, rule: draftOfRule(rule), fromRule: { id: rule.id, name: rule.name } }
  if (draft.sourceKind === 'ta_signals') return { ...chosen, changes }
  return {
    ...chosen,
    sourceKind: 'pine',
    changes: rule.history_days === null || rule.history_days === undefined ? changes : { ...changes, history_days: String(rule.history_days) },
  }
}

/**
 * A run's name without what "Run again with changes" added to it: " (again)" as often as it was, or what is left of one
 * cut at the longest name (the server's ``base_name``, src/admin/backtest_configurations.py).
 */
export function withoutAgain(name: string, longest: number): string {
  let text = name.trim()
  if (text.length >= longest - 1) text = text.replace(/\s*\((?:a(?:g(?:a(?:i(?:n)?)?)?)?)?$/, '')
  return text.replace(/(?:\s*\(again\))+\s*$/, '').trim() || name.trim()
}

/** A draft of a run made before: the same, to be changed and asked for again. */
export function draftOfRun(run: BacktestRun, options: BacktestOptions): BacktestDraft {
  const request = run.request
  const base = newBacktestDraft(options, undefined, assetRef(request.chart.asset), { from: request.from, to: request.to })
  const changes = Object.fromEntries(Object.entries(request.changes).map(([name, value]) => [name, String(value)]))
  const draft: BacktestDraft = {
    ...base,
    name: null,
    tags: request.tags.join(', '),
    indice: request.indice,
    changes,
    repetitions: String(request.baseline?.repetitions ?? options.baseline.repetitions),
    seed: String(request.baseline?.seed ?? options.baseline.seed),
    sweep: request.sweep !== null,
    axes: (request.sweep?.axes ?? []).map((axis) => ({ kind: axis.kind, name: axis.name, values: axis.values.map(String).join(', ') })),
    heldOut: String(request.sweep?.held_out ?? options.sweep.held_out),
    walkForward: request.sweep?.walk_forward ? `${request.sweep.walk_forward.train_days}/${request.sweep.walk_forward.test_days}` : '',
    // Made up again only while the turbos are measured.
    turbos: request.turbos === 'modelled' && options.turbo_model ? 'modelled' : 'recorded',
  }
  if (request.source.kind === 'journal') {
    return { ...draft, sourceKind: 'journal', rule: { ...draft.rule, ...barsDraft(request.chart.bars), side: request.chart.side } }
  }
  if (request.source.kind === 'ta_signals') {
    // A day on paper, or a report: the same signals, read again for the period (a rule deleted since keeps them).
    return {
      ...draft,
      sourceKind: 'ta_signals',
      fromRule: request.source.rule,
      rule: { ...draft.rule, ...barsDraft(request.chart.bars), side: request.chart.side },
    }
  }
  const rule = request.source.rule
  return {
    ...draft,
    sourceKind: 'pine',
    fromRule: request.source.from_rule,
    rule: {
      ...draft.rule,
      scriptId: rule.script.id,
      version: rule.script.version,
      side: rule.side,
      ...barsDraft(rule.bars),
      inputs: Object.fromEntries(rule.inputs.map((entry) => [entry.id, entry.value])),
      inputNames: Object.fromEntries(rule.inputs.map((entry) => [entry.id, { var: entry.var, title: entry.title }])),
      alerts: Object.fromEntries(rule.alerts.map((entry) => [entry.title, entry.action])),
      alertCalls: rule.alert_calls,
      confidencePlot: rule.confidence_plot ?? '',
    },
  }
}

function barsDraft(bars: TaRuleBars): Pick<RuleDraft, 'barsType' | 'timeframe' | 'ticks'> {
  return bars.type === 'range'
    ? { barsType: 'range', timeframe: '1', ticks: String(bars.ticks) }
    : { barsType: 'time', timeframe: bars.timeframe, ticks: '60' }
}

/** The bars asked for: a length typed (90s, 2m) as Pine names it (90S, 2). */
export function draftBars(draft: BacktestDraft): TaRuleBars {
  if (draft.rule.barsType === 'range') return { type: 'range', ticks: Number(draft.rule.ticks) }
  return { type: 'time', timeframe: timeframeOf(draft.rule.timeframe)?.pine ?? draft.rule.timeframe }
}

// ── a setting's value, as typed ──

export function fieldValue(field: Pick<BacktestField, 'kind' | 'choices'>, text: string): BacktestValue | null {
  const value = text.trim()
  if (field.kind === 'boolean') return value === 'true' ? true : value === 'false' ? false : null
  if (field.kind === 'time') return /^([01][0-9]|2[0-3]):[0-5][0-9]$/.test(value) ? value : null
  if (field.kind === 'choice') return field.choices.includes(value) ? value : null
  if (value === '') return null
  const number = Number(value)
  if (!Number.isFinite(number)) return null
  if (field.kind === 'integer' && !Number.isInteger(number)) return null
  return number
}

/** Why a value typed for a setting cannot be used; null when it can. */
export function fieldError(field: BacktestField, text: string): string | null {
  const value = fieldValue(field, text)
  if (value === null) {
    if (field.kind === 'time') return 'A time of day, HH:MM.'
    if (field.kind === 'integer') return 'A whole number.'
    if (field.kind === 'choice') return `One of ${field.choices.join(', ')}.`
    if (field.kind === 'boolean') return 'On or off.'
    return 'A number.'
  }
  if (typeof value === 'number') {
    if (field.least !== null && value < field.least) return `${field.least} at least.`
    if (field.most !== null && value > field.most) return `${field.most} at most.`
  }
  return null
}

/** What each setting is worth in a draft, as typed: changed, or as the options give it. */
export function typedValues(draft: Pick<BacktestDraft, 'changes'>, fields: readonly BacktestField[]): (name: string) => string {
  return (name) => draft.changes[name] ?? String(fields.find((field) => field.name === name)?.value ?? '')
}

/** The changes of a draft that differ from the live value, read as their settings take them; none of a rule that is off. */
export function changesOf(draft: BacktestDraft, fields: readonly BacktestField[]): Record<string, BacktestValue> {
  const typed = typedValues(draft, fields)
  const changes: Record<string, BacktestValue> = {}
  for (const [name, text] of Object.entries(draft.changes)) {
    const field = fields.find((entry) => entry.name === name)
    if (!field || !settingShown(name, typed)) continue
    const value = fieldValue(field, text)
    if (value !== null && (value !== field.value || name === MUST_BE_SAID)) changes[name] = value
  }
  return changes
}

// ── a sweep's walk-forward ──

const WALK_FORWARD = [
  { value: '', label: 'none' },
  { value: '5/1', label: 'choose on 5 days, keep 1' },
  { value: '10/5', label: 'choose on 10 days, keep 5' },
  { value: '20/5', label: 'choose on 20 days, keep 5' },
  { value: '40/10', label: 'choose on 40 days, keep 10' },
]

/** The windows a walk-forward can be asked with, the one a run was made with among them. */
export function walkForwardChoices(current: string): { value: string; label: string }[] {
  if (WALK_FORWARD.some((choice) => choice.value === current)) return WALK_FORWARD
  const windows = windowsOf(current)
  return windows ? [...WALK_FORWARD, { value: current, label: `choose on ${windows.train_days} days, keep ${windows.test_days}` }] : WALK_FORWARD
}

/** "10/5" as the windows of a walk-forward; nothing for anything else. */
export function windowsOf(text: string): BacktestWindows | null {
  const found = /^(\d+)\/(\d+)$/.exec(text.trim())
  if (!found) return null
  const [train, test] = [Number(found[1]), Number(found[2])]
  return train >= 1 && test >= 1 ? { train_days: train, test_days: test } : null
}

// ── a sweep's axes ──

/** The values typed for an axis ("8, 12, 15"), or why they cannot be used. */
export function axisValues(
  axis: AxisDraft,
  fields: readonly BacktestField[],
  inputs: readonly IPineInput[] | null,
  most: number,
): { values: BacktestValue[] } | { error: string } {
  const parts = axis.values.split(',').map((part) => part.trim()).filter((part) => part !== '')
  if (parts.length < 2) return { error: 'Two values at least, separated by commas.' }
  if (parts.length > most) return { error: `${most} values at most.` }
  if (new Set(parts).size !== parts.length) return { error: 'Each value once.' }
  if (axis.kind === 'setting') {
    const field = fields.find((entry) => entry.name === axis.name)
    if (!field) return { error: 'Choose a setting.' }
    const values: BacktestValue[] = []
    for (const part of parts) {
      const text = field.kind === 'boolean' ? (['on', 'true', 'yes'].includes(part.toLowerCase()) ? 'true' : ['off', 'false', 'no'].includes(part.toLowerCase()) ? 'false' : part) : part
      const error = fieldError(field, text)
      if (error) return { error: `${part}: ${error}` }
      values.push(fieldValue(field, text) as BacktestValue)
    }
    return { values }
  }
  const input = inputs?.find((entry) => entry.id === axis.name)
  if (!input) return { error: 'Choose an input of the script.' }
  const values: BacktestValue[] = []
  for (const part of parts) {
    const value = inputValueOf(input, input.type === 'bool' ? part === 'true' : part)
    if (value === null) return { error: `${part}: not a value of this input.` }
    values.push(value)
  }
  return { values }
}

export function sweepCells(axes: readonly { values: unknown[] }[]): number {
  return axes.reduce((product, axis) => product * axis.values.length, axes.length ? 1 : 0)
}

// ── what stops it, and what it becomes ──

const DAY = /^\d{4}-\d{2}-\d{2}$/

export function periodDays(from: string, to: string): number {
  return Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86_400_000) + 1
}

// ── the period: its quick ranges, and its days that can be traded ──

export interface PeriodPreset {
  key: string
  label: string
  from: string
  to: string
}

function isoDay(date: Date): string {
  return date.toISOString().slice(0, 10)
}

/** The day a moment falls on in a timezone, in seconds of the epoch. */
function dayIn(timezone: string, moment: number): string {
  return todayIn(timezone, new Date(moment * 1000))
}

function addDays(day: string, days: number): string {
  const date = new Date(`${day}T00:00:00Z`)
  date.setUTCDate(date.getUTCDate() + days)
  return isoDay(date)
}

/** The same day some months before, or the last of its month when that one is shorter (31 Mar → 28 Feb). */
function monthsBefore(day: string, months: number): string {
  const [year, month, date] = day.split('-').map(Number)
  const length = new Date(Date.UTC(year, month - 1 - months + 1, 0)).getUTCDate()
  return isoDay(new Date(Date.UTC(year, month - 1 - months, Math.min(date, length))))
}

/**
 * The days that can be traded, all of them: from the first to the last that has both turbos of the index and bars of the
 * asset, the newest where there are more than a run may have. Null while none has both.
 */
export function recordedPeriod(
  assets: readonly DataAsset[],
  { asset, indice }: Pick<BacktestDraft, 'asset' | 'indice'>,
  timezone: string,
  longest: number,
): { from: string; to: string } | null {
  const spanOf = (kept: readonly DataAsset[]) => {
    // A history's days are those of its files; the others have their first and last bars.
    const firsts = kept.flatMap((entry) => entry.first_day ?? (entry.first_t ? dayIn(timezone, entry.first_t) : []))
    const lasts = kept.flatMap((entry) => entry.last_day ?? (entry.last_t ? dayIn(timezone, entry.last_t) : []))
    return firsts.length > 0 && lasts.length > 0 ? { from: firsts.sort()[0], to: lasts.sort()[lasts.length - 1] } : null
  }
  // The index the recorder follows with them too: the oldest turbos are left out of a list too long.
  const recorded = assets.filter((entry) => entry.provider === 'saxo' && entry.indice === indice)
  const turbos = recorded.some((entry) => entry.role === 'turbo') ? spanOf(recorded) : null
  const bars = spanOf(assets.filter((entry) => entry.ref === asset))
  if (!turbos || !bars) return null
  const to = turbos.to < bars.to ? turbos.to : bars.to
  const from = [turbos.from, bars.from, addDays(to, 1 - longest)].sort()[2]
  return from <= to ? { from, to } : null
}

/** A draft changed: its period, while it is all the recorded days, goes on being so for the asset and turbos it has now. */
export function withRecordedDays(
  before: BacktestDraft,
  after: BacktestDraft,
  recordedOf: (draft: BacktestDraft) => { from: string; to: string } | null,
): BacktestDraft {
  if (after.asset === before.asset && after.indice === before.indice) return after
  const was = recordedOf(before)
  if (!was || after.from !== was.from || after.to !== was.to) return after
  return { ...after, ...recordedOf(after) }
}

/** How many days of a period can be traded, set against those a result needs to be believed (the verdict's bar). */
export function tradableDays(ready: number, asked: number): { enough: boolean; text: string } {
  const enough = ready >= MIN_DAYS
  return {
    enough,
    text: `${ready} day${ready === 1 ? '' : 's'} of the ${asked} can be traded: ${enough ? 'enough' : 'too few'} to believe a result, which takes ${MIN_DAYS}.`,
  }
}

/**
 * The quick ranges of the period, each ending today (of the backtests' timezone), but last month and the days recorded. A
 * span of months starts the day after the same day that many months before: three months are 92 days at most, a run's
 * limit on recorded turbos.
 */
export function periodPresets(today: string, recorded: { from: string; to: string } | null = null): PeriodPreset[] {
  const [year, month] = today.split('-').map(Number)
  const lastMonthEnd = isoDay(new Date(Date.UTC(year, month - 1, 0)))
  const months = (count: number) => ({ from: addDays(monthsBefore(today, count), 1), to: today })
  return [
    ...(recorded ? [{ key: 'recorded', label: 'All the recorded days', ...recorded }] : []),
    { key: 'last-7-days', label: 'Last 7 days', from: addDays(today, -6), to: today },
    { key: 'last-30-days', label: 'Last 30 days', from: addDays(today, -29), to: today },
    { key: 'this-month', label: 'This month', from: `${today.slice(0, 7)}-01`, to: today },
    { key: 'last-month', label: 'Last month', from: `${lastMonthEnd.slice(0, 7)}-01`, to: lastMonthEnd },
    { key: 'last-3-months', label: 'Last 3 months', ...months(3) },
    { key: 'last-6-months', label: 'Last 6 months', ...months(6) },
    { key: 'last-12-months', label: 'Last 12 months', ...months(12) },
    { key: 'last-2-years', label: 'Last 2 years', ...months(24) },
  ]
}

/** "13 Oct – 30 Oct": the years said when a day is not of the current one. */
export function periodLabel(from: string, to: string, today: string): string {
  const withYear = from.slice(0, 4) !== today.slice(0, 4) || to.slice(0, 4) !== today.slice(0, 4)
  return `${formatDay(from, withYear)} – ${formatDay(to, withYear)}`
}

/** What was recorded of a day: what the period step colours it by, and whether it can be traded ("ready"). */
export type DayState = 'ready' | 'turbos' | 'bars' | 'nothing'

export function dayState(day: BacktestCoverageDay): DayState {
  const turbos = day.turbos.long + day.turbos.short > 0
  const bars = day.asset_bars === null || day.asset_bars > 0
  if (turbos && bars) return 'ready'
  if (turbos) return 'turbos'
  return day.asset_bars ? 'bars' : 'nothing'
}

/**
 * The period cut to the first and last of its days with turbos and bars recorded, the days between kept as they are
 * (a weekend, a day the recorder missed): null when none of its days has them, or when there is nothing to cut.
 */
export function fittedPeriod(coverage: BacktestCoverage, from: string, to: string): { from: string; to: string } | null {
  const ready = coverage.days.filter((day) => day.day >= from && day.day <= to && dayState(day) === 'ready').map((day) => day.day).sort()
  if (ready.length === 0) return null
  const fitted = { from: ready[0], to: ready[ready.length - 1] }
  return fitted.from === from && fitted.to === to ? null : fitted
}

/** What stops the draft from being sent, in the words of the form. */
export function backtestProblems(
  draft: BacktestDraft,
  options: BacktestOptions,
  inputs: readonly IPineInput[] | null,
): string[] {
  const problems: string[] = []
  if (!DAY.test(draft.from) || !DAY.test(draft.to)) problems.push('Choose the period.')
  else if (draft.to < draft.from) problems.push('The period ends before it starts.')
  else if (periodDays(draft.from, draft.to) > periodLimit(draft, options)) problems.push(`A period of ${periodLimit(draft, options)} days at most.`)
  if (draft.turbos === 'modelled' && !options.turbo_model) problems.push('The turbos have not been measured yet: measure them on the Backtests page.')
  if (!parseAsset(draft.asset)) problems.push('Choose the asset.')
  if (draft.rule.barsType === 'range') {
    const ticks = Number(draft.rule.ticks)
    if (!Number.isInteger(ticks) || ticks < 1 || ticks > MAX_RANGE_TICKS) problems.push(`Range bars are 1 to ${MAX_RANGE_TICKS} ticks.`)
  } else if (!timeframeOf(draft.rule.timeframe)) {
    problems.push('Bars of 10 seconds to a day: write their length as 45s, 90s or 2m.')
  }
  if (draft.sourceKind === 'pine') {
    if (!draft.rule.scriptId) problems.push('Choose the script.')
    const fields = ruleFields(draft.rule, inputs as IPineInput[] | null)
    if (fields.alerts.length === 0 && fields.alert_calls !== 'message') problems.push('Make at least one alert of the script a signal.')
  }
  if (draft.sourceKind === 'ta_signals' && !draft.fromRule) problems.push('Choose the rule whose signals are traded.')
  const typed = typedValues(draft, options.fields)
  for (const [name, text] of Object.entries(draft.changes)) {
    const field = options.fields.find((entry) => entry.name === name)
    const error = field && settingShown(name, typed) ? fieldError(field, text) : null
    if (error) problems.push(`${field?.label}: ${error}`)
  }
  const swept = draft.sweep ? draft.axes.filter((axis) => axis.kind === 'setting').map((axis) => axis.name) : []
  problems.push(...ruleProblems(typed, new Set(Object.keys(draft.changes)), swept))
  if (draft.sweep) {
    if (draft.axes.length === 0) problems.push('A sweep tries the values of one or two settings.')
    for (const axis of draft.axes) {
      const read = axisValues(axis, options.fields, inputs, options.sweep.values)
      if ('error' in read) problems.push(`${axis.name || 'An axis'}: ${read.error}`)
    }
    if (draft.axes.some((axis) => axis.kind === 'input') && draft.sourceKind === 'journal') {
      problems.push('A replay of the journal has no script inputs to try.')
    }
    if (draft.axes.some((axis) => axis.kind === 'input') && draft.sourceKind === 'ta_signals') {
      problems.push('The signals a rule raised have no script inputs to try: its script is not run again.')
    }
    const cells = sweepCells(draft.axes.map((axis) => {
      const read = axisValues(axis, options.fields, inputs, options.sweep.values)
      return { values: 'values' in read ? read.values : [] }
    }))
    if (cells > options.sweep.cells) problems.push(`${cells} combinations: ${options.sweep.cells} at most.`)
    const heldOut = Number(draft.heldOut)
    if (!(heldOut >= options.sweep.least && heldOut <= options.sweep.most)) {
      problems.push(`The days held out are ${typedPercent(options.sweep.least * 100)} to ${typedPercent(options.sweep.most * 100)} of them.`)
    }
  } else {
    const repetitions = Number(draft.repetitions)
    if (!Number.isInteger(repetitions) || repetitions < 0 || repetitions > options.baseline.most) {
      problems.push(`0 to ${options.baseline.most} repetitions with entries at random.`)
    }
    const seed = Number(draft.seed)
    if (!Number.isInteger(seed) || seed < 0) problems.push('The seed is a whole number.')
  }
  return problems
}

export function tagsOf(text: string): string[] {
  return [...new Set(text.split(',').map((tag) => tag.trim()).filter(Boolean))]
}

/** The request a draft becomes. */
export function requestOf(draft: BacktestDraft, options: BacktestOptions, inputs: readonly IPineInput[] | null): BacktestRequestBody {
  const asset = parseAsset(draft.asset) as BacktestAsset
  const bars = draftBars(draft)
  const body: BacktestRequestBody = {
    name: draft.name?.trim() || undefined,
    tags: tagsOf(draft.tags),
    from: draft.from,
    to: draft.to,
    indice: draft.indice,
    source: { kind: 'journal' },
    changes: changesOf(draft, options.fields),
    ...(draft.turbos === 'modelled' ? { turbos: 'modelled' as const } : {}),
  }
  if (draft.sourceKind === 'pine') {
    const fields = ruleFields(draft.rule, inputs as IPineInput[] | null)
    body.source = {
      kind: 'pine',
      script: fields.script,
      asset,
      side: draft.rule.side,
      bars,
      inputs: fields.inputs,
      alerts: fields.alerts,
      alert_calls: fields.alert_calls,
      confidence_plot: fields.confidence_plot,
      from_rule: draft.fromRule,
    }
  } else {
    if (draft.sourceKind === 'ta_signals' && draft.fromRule) body.source = { kind: 'ta_signals', rule: draft.fromRule }
    body.chart = { asset, side: draft.rule.side, bars }
  }
  if (draft.sweep) {
    body.sweep = {
      axes: draft.axes.map((axis): BacktestSweepAxis => {
        const read = axisValues(axis, options.fields, inputs, options.sweep.values)
        return { kind: axis.kind, name: axis.name, values: 'values' in read ? read.values : [] }
      }),
      held_out: Number(draft.heldOut),
      walk_forward: windowsOf(draft.walkForward),
    }
  } else {
    body.baseline = { repetitions: Number(draft.repetitions), seed: Number(draft.seed) }
  }
  return body
}
