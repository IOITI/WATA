// What a run asked again with changes is called: the name of the run it repeats, then what was changed of it, so that two
// runs of one strategy are told apart in every list ("Kernel VWAP: stop-loss -10 %, take-profit 3 %"). Pure.

import type { IPineInput } from 'pinets'

import { barsLabel, ruleFields } from '@/features/ta/signals/ruleModel'
import type { BacktestField, BacktestOptions, BacktestRun, BacktestValue, TaScriptSummary } from '@/lib/types'

import { changesOf, draftBars, parseAsset, withoutAgain } from './form'
import type { BacktestDraft } from './form'
import { assetLabel, showValue } from './model'
import { SHORT, shortName } from './settingNames'

/** A change in a name: what was changed, then what to. */
export interface NamedChange {
  label: string
  value: string
}

const word = (value: unknown) => (typeof value === 'boolean' ? (value ? 'on' : 'off') : String(value))

function valueIn(value: BacktestValue | undefined, field: BacktestField): string {
  const shown = value ?? field.value
  // A choice in a word: what the form says of it is a sentence.
  return field.kind === 'choice' || typeof shown === 'boolean' ? word(shown).replaceAll('_', ' ') : showValue(shown, field)
}

const same = (one: unknown, other: unknown) => JSON.stringify(one) === JSON.stringify(other)

/** What a change is called in a name, but an input of the script, which has its own title. */
const KNOWN = ['on', 'bars', 'side', 'signals', 'script', 'alerts', 'turbos of', 'turbos', 'sweep', ...Object.values(SHORT)]

/** Whether a part of a name ("limit 0.5 %") says one of these changes: by the longest label it begins with ("limit waits"). */
function saysOne(item: string, changes: readonly NamedChange[]): boolean {
  const labels = [...KNOWN, ...changes.map(({ label }) => label)].filter((label) => item.startsWith(`${label} `))
  const longest = labels.sort((one, other) => other.length - one.length)[0]
  return changes.some(({ label }) => label === longest)
}

/**
 * What a draft changed of the one a run was taken back as, in the order of the form: everything that makes another
 * configuration of it. Its days, its random entries, its name and its tags do not.
 */
export function namedChanges(
  before: BacktestDraft,
  draft: BacktestDraft,
  options: Pick<BacktestOptions, 'fields'>,
  meta: readonly IPineInput[] | null,
  scripts: readonly TaScriptSummary[],
): NamedChange[] {
  const changes: NamedChange[] = []
  const say = (is: boolean, label: string, value: () => string) => {
    if (is) changes.push({ label, value: value() })
  }
  const asset = parseAsset(draft.asset)
  say(draft.asset !== before.asset && asset !== null, 'on', () => assetLabel(asset as NonNullable<typeof asset>))
  say(!same(draftBars(draft), draftBars(before)), 'bars', () => barsLabel(draftBars(draft)))
  say(draft.rule.side !== before.rule.side, 'side', () => draft.rule.side)
  say(draft.sourceKind !== before.sourceKind, 'signals', () => ({ pine: 'of its script', journal: 'received', ta_signals: 'raised' })[draft.sourceKind])
  if (draft.sourceKind === 'pine') {
    const [now, then] = [ruleFields(draft.rule, meta as IPineInput[] | null), ruleFields(before.rule, meta as IPineInput[] | null)]
    say(!same(now.script, then.script) && now.script.id !== '', 'script', () => {
      const named = now.script.id === then.script.id ? '' : `${scripts.find((script) => script.id === now.script.id)?.name ?? now.script.id} `
      return `${named}v${now.script.version}`
    })
    // Another script has inputs and alerts of its own: its name says it all.
    if (now.script.id === then.script.id && before.sourceKind === 'pine') {
      for (const id of new Set([...now.inputs, ...then.inputs].map((input) => input.id))) {
        const [set, was] = [now.inputs, then.inputs].map((inputs) => inputs.find((input) => input.id === id))
        const input = meta?.find((entry) => entry.id === id)
        say(!same(set?.value, was?.value), set?.title ?? was?.title ?? input?.title ?? id, () => word(set?.value ?? input?.defval ?? 'default'))
      }
      say(!same(now.alerts, then.alerts) || now.alert_calls !== then.alert_calls, 'alerts', () => 'changed')
    }
  }
  say(draft.indice !== before.indice, 'turbos of', () => draft.indice)
  say(draft.turbos !== before.turbos, 'turbos', () => (draft.turbos === 'modelled' ? 'made up' : 'recorded'))
  const [now, then] = [changesOf(draft, options.fields), changesOf(before, options.fields)]
  for (const field of options.fields) say(now[field.name] !== then[field.name], shortName(field), () => valueIn(now[field.name], field))
  const swept = (given: BacktestDraft) => (given.sweep ? given.axes.map(({ kind, name, values }) => [kind, name, values.replaceAll(' ', '')]) : null)
  say(!same(swept(draft), swept(before)), 'sweep', () =>
    draft.sweep
      ? draft.axes.map((axis) => {
          const field = options.fields.find((entry) => entry.name === axis.name)
          return field ? shortName(field) : (meta?.find((input) => input.id === axis.name)?.title ?? axis.name)
        }).filter(Boolean).join(' × ') || 'on'
      : 'off')
  return changes
}

/**
 * A run's name and what was changed of it. Changed again, the new value takes the place of the one its name said; too
 * long, what it said before goes first, then the last changes are counted.
 */
export function nameWith(base: string, changes: readonly NamedChange[], longest: number): string {
  if (changes.length === 0) return `${base} (again)`.slice(0, longest)
  const cut = base.indexOf(': ')
  const root = cut < 0 ? base : base.slice(0, cut)
  const kept = cut < 0 ? [] : base.slice(cut + 2).split(', ').filter((item) => !saysOne(item, changes))
  const said = changes.map(({ label, value }) => `${label} ${value}`)
  const written = (items: readonly string[], left: number) => `${root}: ${items.join(', ')}${left > 0 ? ` and ${left} more` : ''}`
  const whole = written([...kept, ...said], 0)
  if (whole.length <= longest) return whole
  for (let shown = said.length; shown > 0; shown -= 1) {
    const name = written(said.slice(0, shown), said.length - shown)
    if (name.length <= longest) return name
  }
  return whole.slice(0, longest)
}

/** What "Run again with changes" calls its run until its name is written by hand. */
export function nameAgain(
  run: Pick<BacktestRun, 'request'>,
  before: BacktestDraft,
  draft: BacktestDraft,
  options: BacktestOptions,
  meta: readonly IPineInput[] | null,
  scripts: readonly TaScriptSummary[],
): string {
  const longest = options.limits.name_length
  return nameWith(withoutAgain(run.request.name, longest), namedChanges(before, draft, options, meta, scripts), longest)
}
