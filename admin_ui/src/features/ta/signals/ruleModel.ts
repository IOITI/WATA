// A signal rule between the page and the admin: the draft its dialog edits, what
// is saved of it, and what a save changes. Pure, so that it is tested alone.

import { formatDateTime } from 'ioiti-ui'
import type { IPineInput } from 'pinets'

import { momentOf } from '@/features/prices/chartData'
import type { ChartMark } from '@/features/prices/chartData'
import { ApiError } from '@/lib/api'
import { asPagesWrite } from '@/lib/sentence'
import type {
  BacktestRun, TaAlertAction, TaComparisonRow, TaRule, TaRuleBars, TaRuleFields, TaRuleMode, TaRuleState, TaScriptSummary,
} from '@/lib/types'

import { timeframeOf } from '../engine/timeframes'

export const MODE_LABEL: Record<TaRuleMode, string> = { off: 'Off', shadow: 'Shadow', live: 'Live' }

/** A rule's own page: its state, evidence, history and actions (SignalRulePage.tsx). */
export const rulePath = (id: string) => `/ta/signals/${encodeURIComponent(id)}`

/** The server's refusal of a rule not ready, which the page may not have seen coming (its view is 10 s old at most). */
export const notReadyRefusal = (error: Error | null) =>
  error instanceof ApiError && error.status === 409 && error.message.startsWith('Not ready to go live')

/**
 * What a refusal of a rule's change says to the operator where the page knows more than the server's words (the rules
 * changed since it read them); null otherwise: the error is said as the application says it (useDescribeError).
 */
export const conflictText = (error: Error | null) =>
  error instanceof ApiError && error.status === 409 && error.message.includes('changed meanwhile')
    ? 'The rules changed since this page read them: they are read again, try once more.'
    : null

/** What the TA engine says of a rule it runs (its state in ta_engine_state), in words and a tone. */
export const ENGINE_STATE: Record<string, { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' }> = {
  loading: { label: 'Loading', tone: 'warning' },
  waiting: { label: 'Waiting for bars', tone: 'warning' },
  running: { label: 'Running', tone: 'success' },
  error: { label: 'Failing', tone: 'danger' },
  off: { label: 'Off', tone: 'neutral' },
}

/** The heap of each runner of the TA engine (src/ta_engine/settings.py): what holds a run its runner let go. */
const RUNNER_HEAP = {
  shadow: 'trade.config.ta_engine.shadow_runner_memory_mb',
  live: 'trade.config.ta_engine.runner_memory_mb',
} as const

/**
 * How the engine runs a rule's new bars when they do not continue its run, as its state says it: since when its
 * run was let go and why (for its runner's heap, the setting that would hold it), or its script's own reason.
 * Null while they continue its run. ``letGo``: a run let go, which a page says as a warning.
 */
export function wholeLine(figures: TaRuleState['figures'], timeZone: string): { text: string; letGo: boolean } | null {
  if (!figures.whole) return null
  if (!figures.whole_since) return { text: `Each new bar runs it whole: ${asPagesWrite(figures.whole)}.`, letGo: false }
  const heap = figures.whole_for === 'heap'
    ? ` A larger heap for its runner holds its run: ${figures.runner === 'shadow' ? RUNNER_HEAP.shadow : RUNNER_HEAP.live}, read at the engine's start.`
    : ''
  return {
    text: `Each new bar runs it whole since ${formatDateTime(figures.whole_since, timeZone, false)}, until the daily restart: ${asPagesWrite(figures.whole)}.${heap}`,
    letGo: true,
  }
}

/** A rule's mode, in a colour: never red nor amber, which say that a rule fails or that something is to be seen to. */
export const MODE_TONE: Record<TaRuleMode, 'neutral' | 'info'> = { off: 'neutral', shadow: 'neutral', live: 'info' }

const MODE_ORDER: Record<TaRuleMode, number> = { live: 0, shadow: 1, off: 2 }

/** Puts the live rules first, then those in shadow, then those that are off. */
export const byMode = (one: { mode: TaRuleMode }, other: { mode: TaRuleMode }) => MODE_ORDER[one.mode] - MODE_ORDER[other.mode]

export const ALERT_ACTIONS: { value: TaAlertAction; label: string }[] = [
  { value: 'ignore', label: 'Nothing' },
  { value: 'long', label: 'Long' },
  { value: 'short', label: 'Short' },
  { value: 'close-position', label: 'Close positions' },
  { value: 'message', label: 'What its message says' },
]

export const ACTION_LABEL: Record<TaAlertAction, string> = Object.fromEntries(
  ALERT_ACTIONS.map((entry) => [entry.value, entry.label]),
) as Record<TaAlertAction, string>

export const MAX_RANGE_TICKS = 100_000
export const MAX_HISTORY_DAYS = 30
const INDICE = /^[a-z0-9][a-z0-9_-]{0,31}$/

/** A rule's days of bars before each engine day, in words: its own, or the engine's. */
export function historyLabel(days: number | null | undefined): string {
  if (days === null || days === undefined) return 'The engine’s'
  return days === 0 ? 'None: from the restart' : `${days} day${days === 1 ? '' : 's'}`
}

export function barsLabel(bars: TaRuleBars): string {
  if (bars.type === 'range') return `Range ${bars.ticks}`
  return timeframeOf(bars.timeframe)?.label ?? bars.timeframe
}

/** The newer versions a rule could run: of its script, and of each library it pinned. */
export function updatesOf(rule: TaRule): { script: number | null; libraries: { name: string; from: number; to: number }[] } {
  const script = rule.latest.script !== null && rule.latest.script > rule.script.version ? rule.latest.script : null
  const libraries = rule.libraries.flatMap((entry) => {
    const latest = rule.latest.libraries[entry.name]
    return latest != null && latest > entry.version ? [{ name: entry.name, from: entry.version, to: latest }] : []
  })
  return { script, libraries }
}

/** The alerts that make signals, as a sentence: what going live sends. */
export function mappedAlerts(rule: Pick<TaRule, 'alerts' | 'alert_calls'>): string[] {
  const mapped = rule.alerts
    .filter((entry) => entry.action !== 'ignore')
    .map((entry) => `“${entry.title}” → ${ACTION_LABEL[entry.action].toLowerCase()}`)
  if (rule.alert_calls === 'message') mapped.push('every alert() call → what its message says')
  return mapped
}

const SIGNAL_WORD: Record<TaAlertAction, string> = { long: 'long', short: 'short', 'close-position': 'close', message: 'as its message says', ignore: '' }

/** What its alerts become, each signal once: "long, short, close"; null when none of them makes one. */
export function signalsSaid(rule: Pick<TaRule, 'alerts' | 'alert_calls'>): string | null {
  const actions = new Set<TaAlertAction>(rule.alerts.map((entry) => entry.action))
  if (rule.alert_calls === 'message') actions.add('message')
  return ALERT_ACTIONS.filter(({ value }) => value !== 'ignore' && actions.has(value)).map(({ value }) => SIGNAL_WORD[value]).join(', ') || null
}

export type InputValue = number | string | boolean

export interface RuleDraft {
  name: string
  scriptId: string
  version: number
  epic: string
  side: 'bid' | 'ask'
  barsType: 'time' | 'range'
  timeframe: string
  ticks: string
  indice: string
  /** The inputs the rule sets, by their id in the script; the others keep the script's defaults. */
  inputs: Record<string, InputValue>
  /** What the rule knew of its inputs when it was opened: kept while the script's own are not read. */
  inputNames: Record<string, { var: string | null; title: string | null }>
  /** What each alertcondition() becomes, by its title. */
  alerts: Record<string, TaAlertAction>
  alertCalls: 'ignore' | 'message'
  confidencePlot: string
  /** Its own days of bars before each engine day, as typed; empty: the engine's. */
  historyDays: string
}

export function draftOfRule(rule: TaRule): RuleDraft {
  return {
    name: rule.name,
    scriptId: rule.script.id,
    version: rule.script.version,
    epic: rule.asset.key,
    side: rule.side,
    barsType: rule.bars.type,
    timeframe: rule.bars.type === 'time' ? rule.bars.timeframe : '1',
    ticks: rule.bars.type === 'range' ? String(rule.bars.ticks) : '60',
    indice: rule.indice,
    inputs: Object.fromEntries(rule.inputs.map((entry) => [entry.id, entry.value])),
    inputNames: Object.fromEntries(rule.inputs.map((entry) => [entry.id, { var: entry.var, title: entry.title }])),
    alerts: Object.fromEntries(rule.alerts.map((entry) => [entry.title, entry.action])),
    alertCalls: rule.alert_calls,
    confidencePlot: rule.confidence_plot ?? '',
    historyDays: rule.history_days === null || rule.history_days === undefined ? '' : String(rule.history_days),
  }
}

export function newDraft(script: TaScriptSummary | undefined, instrument: { epic: string; label: string } | undefined, indices: string[]): RuleDraft {
  const indice = instrument && indices.includes(instrument.label) ? instrument.label : indices[0] ?? instrument?.label ?? ''
  return {
    name: script && instrument ? `${script.name} on ${instrument.epic}` : '',
    scriptId: script?.id ?? '',
    version: script?.version ?? 1,
    epic: instrument?.epic ?? '',
    side: 'bid',
    barsType: 'time',
    timeframe: '1',
    ticks: '60',
    indice,
    inputs: {},
    inputNames: {},
    alerts: {},
    alertCalls: 'ignore',
    confidencePlot: '',
    historyDays: '',
  }
}

/**
 * A rule made from a backtest of a Pine script: its script version, inputs, alerts, side and bars, on
 * the Capital.com instrument of its indice, the feed the engine reads. A range read on another asset is
 * the same move in points, counted in the instrument's own tick: R6000 on Dukascopy's us100 (0.001) is
 * R60 on Capital.com's US100 (0.1). Null for a replay of the journal, which has no script.
 */
export function ruleDraftOfRun(
  run: BacktestRun,
  instruments: readonly { epic: string; label: string }[],
  tickOf: (ref: string) => number | null | undefined,
): RuleDraft | null {
  const request = run.request
  if (request.source.kind !== 'pine') return null
  const rule = request.source.rule
  const asset = request.chart.asset
  const epic =
    (asset.provider === 'capital' && instruments.some((instrument) => instrument.epic === asset.key) ? asset.key : null) ??
    instruments.find((instrument) => instrument.label === request.indice)?.epic ??
    instruments[0]?.epic ??
    ''
  const bars = request.chart.bars
  let ticks = bars.type === 'range' ? bars.ticks : 60
  if (bars.type === 'range' && !(asset.provider === 'capital' && asset.key === epic)) {
    const [from, to] = [tickOf(`${asset.provider}/${asset.key}`), tickOf(`capital/${epic}`)]
    if (from && to) ticks = Math.max(1, Math.round((bars.ticks * from) / to))
  }
  const history = request.changes.history_days
  return {
    name: `${rule.name} on ${epic}`,
    scriptId: rule.script.id,
    version: rule.script.version,
    epic,
    side: request.chart.side,
    barsType: bars.type,
    timeframe: bars.type === 'time' ? bars.timeframe : '1',
    ticks: String(ticks),
    indice: request.indice,
    inputs: Object.fromEntries(rule.inputs.map((entry) => [entry.id, entry.value])),
    inputNames: Object.fromEntries(rule.inputs.map((entry) => [entry.id, { var: entry.var, title: entry.title }])),
    alerts: Object.fromEntries(rule.alerts.map((entry) => [entry.title, entry.action])),
    alertCalls: rule.alert_calls,
    confidencePlot: rule.confidence_plot ?? '',
    historyDays: history === null || history === undefined ? '' : String(history),
  }
}

/** A section of a script's inputs: those of one group, by its name, or those of no group declared together. */
export interface InputSection<T> {
  group: string | null
  inputs: T[]
}

/**
 * A script's inputs in the sections it declares them in (the `group` of its input calls, the sections of
 * TradingView's Inputs tab): each group where its first input is declared, with all of its inputs in their
 * order, and the inputs of no group where they are declared, between the groups.
 */
export function inputSections<T extends Pick<IPineInput, 'group'>>(inputs: readonly T[]): InputSection<T>[] {
  const sections: InputSection<T>[] = []
  const groups = new Map<string, InputSection<T>>()
  for (const input of inputs) {
    // Pine compares a group's name as it is written: "Kernel" and "kernel" are two.
    const group = input.group ? input.group : null
    const last = sections[sections.length - 1]
    if (group === null) {
      if (last?.group === null) last.inputs.push(input)
      else sections.push({ group: null, inputs: [input] })
      continue
    }
    const section = groups.get(group)
    if (section) {
      section.inputs.push(input)
      continue
    }
    const added = { group, inputs: [input] }
    groups.set(group, added)
    sections.push(added)
  }
  return sections
}

/** A value typed for an input, as its type has it; null when it is not one. */
export function inputValueOf(meta: Pick<IPineInput, 'type' | 'minval' | 'maxval'>, raw: string | boolean): InputValue | null {
  if (typeof raw === 'boolean') return meta.type === 'bool' ? raw : null
  if (meta.type === 'int' || meta.type === 'float' || meta.type === 'price' || meta.type === 'time') {
    if (raw.trim() === '') return null
    const value = Number(raw)
    if (!Number.isFinite(value) || (meta.type === 'int' && !Number.isInteger(value))) return null
    if ((meta.minval !== undefined && value < meta.minval) || (meta.maxval !== undefined && value > meta.maxval)) return null
    return value
  }
  return raw
}

function sameValue(first: unknown, second: unknown): boolean {
  return first === second || (typeof first === 'number' && typeof second === 'number' && Math.abs(first - second) < 1e-12)
}

/**
 * What is saved of a draft. An input is saved when it differs from the script's
 * default (``meta``, the script's inputs as PineTS reads them); without them,
 * the draft's inputs are kept as they are.
 */
export function ruleFields(draft: RuleDraft, meta: IPineInput[] | null): TaRuleFields {
  const byId = new Map((meta ?? []).map((input) => [input.id, input]))
  const inputs = Object.entries(draft.inputs)
    .filter(([id, value]) => {
      if (meta === null) return true
      const input = byId.get(id)
      return input !== undefined && !sameValue(input.defval, value)
    })
    .map(([id, value]) => {
      const input = byId.get(id)
      const known = draft.inputNames[id]
      return { id, var: input ? input.varId ?? null : known?.var ?? null, title: input ? input.title ?? null : known?.title ?? null, value }
    })
    .sort((first, second) => Number(first.id.slice(3)) - Number(second.id.slice(3)))
  const bars: TaRuleBars =
    draft.barsType === 'range' ? { type: 'range', ticks: Number(draft.ticks) } : { type: 'time', timeframe: draft.timeframe }
  return {
    name: draft.name.trim(),
    asset: { provider: 'capital', key: draft.epic },
    side: draft.side,
    bars,
    script: { id: draft.scriptId, version: draft.version },
    inputs,
    alerts: Object.entries(draft.alerts)
      .filter(([, action]) => action !== 'ignore')
      .map(([title, action]) => ({ title, action })),
    alert_calls: draft.alertCalls,
    confidence_plot: draft.confidencePlot || null,
    indice: draft.indice,
    history_days: draft.historyDays.trim() === '' ? null : Number(draft.historyDays),
  }
}

/** The steps of the rule's dialog whose fields a draft's checks read: what it runs, and the market it runs on. */
export type RuleStep = 'script' | 'market'

export interface RuleProblem {
  step: RuleStep
  text: string
}

/** What stops a draft from being saved, in the words of its fields, each with the step of the dialog they are on. */
export function draftProblems(draft: RuleDraft, otherNames: string[]): RuleProblem[] {
  const problems: RuleProblem[] = []
  const say = (step: RuleStep, text: string) => problems.push({ step, text })
  const name = draft.name.trim()
  if (!name) say('script', 'The rule needs a name.')
  else if (otherNames.some((other) => other.toLocaleLowerCase() === name.toLocaleLowerCase())) {
    say('script', `A rule named “${name}” already exists.`)
  }
  if (!draft.scriptId) say('script', 'Choose the script it runs.')
  if (!draft.epic) say('market', 'Choose the asset it runs on.')
  if (draft.barsType === 'range') {
    const ticks = Number(draft.ticks)
    if (!Number.isInteger(ticks) || ticks < 1 || ticks > MAX_RANGE_TICKS) say('market', `Range bars are 1 to ${MAX_RANGE_TICKS} ticks.`)
  }
  if (!INDICE.test(draft.indice)) say('market', 'Choose the index its signals are for.')
  if (draft.historyDays.trim() !== '') {
    const days = Number(draft.historyDays)
    if (!Number.isInteger(days) || days < 0 || days > MAX_HISTORY_DAYS) {
      say('market', `Its history is 0 to ${MAX_HISTORY_DAYS} days, or left empty for the engine’s.`)
    }
  }
  return problems
}

function described(value: unknown): string {
  if (value === null || value === undefined || value === '') return '—'
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

export interface RuleChange {
  label: string
  before: string
  after: string
}

/** What saving ``after`` changes of ``before`` (everything, for a new rule), as the review lists it. */
export function ruleChanges(before: TaRule | null, after: TaRuleFields, scriptName: (id: string) => string): RuleChange[] {
  const changes: RuleChange[] = []
  const add = (label: string, old: unknown, next: unknown) => {
    if (before !== null && described(old) === described(next)) return
    changes.push({ label, before: before === null ? '—' : described(old), after: described(next) })
  }
  add('Name', before?.name, after.name)
  add(
    'Script',
    before ? `${scriptName(before.script.id)} v${before.script.version}` : null,
    `${scriptName(after.script.id)} v${after.script.version}`,
  )
  add('Asset', before ? `${before.asset.key} · ${before.side}` : null, `${after.asset.key} · ${after.side}`)
  add('Bars', before ? barsLabel(before.bars) : null, barsLabel(after.bars))
  add('Index', before?.indice, after.indice)
  const inputsOf = (entries: { id: string; title: string | null; value: InputValue }[]) =>
    entries.map((entry) => `${entry.title ?? entry.id} = ${described(entry.value)}`).join(', ') || 'the script’s defaults'
  add('Inputs', before ? inputsOf(before.inputs) : null, inputsOf(after.inputs))
  const alertsOf = (rule: Pick<TaRule, 'alerts' | 'alert_calls'>) => mappedAlerts(rule).join('; ') || 'none'
  add('Signals', before ? alertsOf(before) : null, alertsOf(after))
  add('Confidence', before?.confidence_plot ?? null, after.confidence_plot)
  add('History', before ? historyLabel(before.history_days) : null, historyLabel(after.history_days))
  return changes
}

/** What a rule runs, by the words of its changes: the server's runFields (internal/pine/rules.go). */
const WHAT_IT_RUNS = new Set(['Script', 'Asset', 'Bars', 'Inputs', 'History'])

/** Whether changes give the engine other code, or other bars, to run: the rule's days in shadow are then counted again. */
export const changesItsRun = (changes: readonly RuleChange[]) => changes.some((change) => WHAT_IT_RUNS.has(change.label))

const SHAPE: Record<string, ChartMark['shape']> = { long: 'arrowUp', short: 'arrowDown' }

/** Each side's signals on the bars of the day: WATA's above them, TradingView's below, the ones left alone to be seen first. */
export function comparisonMarkers(rows: readonly TaComparisonRow[]): ChartMark[] {
  return rows.flatMap((row, index) => {
    const paired = row.wata !== null && row.tradingview !== null
    const sides = [
      { t: momentOf(row.wata?.bar_time), position: 'above' as const, who: 'WATA' },
      { t: momentOf(row.tradingview?.signal_timestamp), position: 'below' as const, who: 'TV' },
    ]
    return sides.flatMap(({ t, position, who }): ChartMark[] =>
      t === null
        ? []
        : [
            {
              id: `${index}-${who}`,
              t,
              shape: SHAPE[row.action ?? ''] ?? 'circle',
              tone: paired ? (who === 'WATA' ? 'info' : 'neutral') : 'warning',
              label: `${who} ${row.action ?? ''}`.trim(),
              position,
            },
          ],
    )
  })
}
