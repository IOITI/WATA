import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Button,
  Checkbox,
  cn,
  Combobox,
  DateRangePicker,
  DropdownMenu,
  EmptyText,
  FilterBar,
  Fold,
  formatDay,
  formatMoney,
  formatNumber,
  Input,
  ItemList,
  Section,
  Select,
  Switch,
  toIsoDay,
  Views,
} from 'ioiti-ui'
import type { DateRange } from 'ioiti-ui'
import { CalendarRange, ChevronDown, FoldHorizontal, Plus, RotateCcw, Trash2 } from 'lucide-react'
import type { IPineInput } from 'pinets'
import { useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'

import { todayIn } from '@/features/prices/chartData'
import { BarsFields, ScriptChoice, ScriptSettings } from '@/features/ta/signals/RuleFields'
import type { ScriptInputs } from '@/features/ta/signals/useScriptInputs'
import { barsLabel } from '@/features/ta/signals/ruleModel'
import type { RuleDraft } from '@/features/ta/signals/ruleModel'
import { api } from '@/lib/api'
import { typedPercent } from '@/lib/percent'
import type { BacktestCoverage, BacktestField, BacktestOptions, DataAsset, OwnRule, TaRule, TaScriptSummary } from '@/lib/types'

import { executionChanges, executionSentence } from './execution'
import { FieldInput } from './FieldInput'
import {
  axisValues,
  changesOf,
  dayState,
  draftBars,
  fieldError,
  fittedPeriod,
  parseAsset,
  periodDays,
  periodLabel,
  periodLimit,
  periodPresets,
  rangeHint,
  strategyAssets,
  sweepCells,
  tagsOf,
  tradableDays,
  typedValues,
  walkForwardChoices,
} from './form'
import type { AxisDraft, BacktestDraft, DayState } from './form'
import { assetLabel, settingChanges, showValue } from './model'
import { MUST_BE_SAID, RULE_TITLE, ruleHints, settingShown } from './ownRules'
import { matches, searchedAs } from './settingNames'
import { SettingChanges } from './parts'
import { TagsField } from './TagsField'
import { measureSentence, underlyingLabel } from './turboModel'

type Update = (changes: Partial<BacktestDraft>) => void

/** A part of a step: a Section, what it holds spaced as a step's fields are. */
function Part({ title, description, children }: { title: string; description?: ReactNode; children: ReactNode }) {
  return (
    <Section title={title} description={description}>
      <div className="space-y-3">{children}</div>
    </Section>
  )
}

// ── 1. the asset and its bars ──

export function AssetStep({
  draft,
  update,
  updateRule,
  assets,
  rules,
  onRule,
}: {
  draft: BacktestDraft
  update: Update
  updateRule: (changes: Partial<RuleDraft>) => void
  assets: readonly DataAsset[]
  rules: readonly TaRule[]
  onRule: (rule: TaRule) => void
}) {
  const offered = strategyAssets(assets)
  const chosen = parseAsset(draft.asset)
  const assetFieldId = useId()
  const tick = assets.find((asset) => asset.ref === draft.asset)?.tick
  return (
    <div className="space-y-5 text-sm">
      {rules.length > 0 && (
        <Part
          title="Start from a signal rule"
          description="Its script, inputs and alerts, its asset and its bars, as the Signal rules page has them: everything can still be changed."
        >
          <div className="max-w-md">
            <Select
              aria-label="Signal rule to start from"
              value={draft.fromRule?.id ?? ''}
              onChange={(event) => {
                const rule = rules.find((entry) => entry.id === event.target.value)
                if (rule) onRule(rule)
              }}
              options={[{ value: '', label: 'None' }, ...rules.map((rule) => ({ value: rule.id, label: rule.name }))]}
            />
          </div>
        </Part>
      )}
      <Part
        title="Asset and bars"
        description="What the strategy reads: an asset of the Data pages, as time bars or range bars. A replay draws its days on it."
      >
        <div className="grid gap-4 sm:grid-cols-2">
          {/* A label beside the field, not around it: a label passes an option's click on to its field. */}
          <div className="flex flex-col gap-1 sm:col-span-2">
            <label htmlFor={assetFieldId} className="text-xs text-text-secondary">
              Asset
            </label>
            <Combobox
              id={assetFieldId}
              className="w-full"
              value={draft.asset || null}
              onChange={(value) => value && update({ asset: value })}
              options={offered.some((option) => option.value === draft.asset) || !chosen ? offered : [{ value: draft.asset, label: assetLabel(chosen) }, ...offered]}
              placeholder="Choose an asset"
              searchPlaceholder="A name or a symbol…"
              emptyText="No asset of that name."
            />
          </div>
          <BarsFields draft={draft.rule} update={updateRule} rangeNote={rangeHint(draft.rule.ticks, tick)} />
        </div>
        <Fold open={chosen?.provider === 'saxo'}>
          <p className="text-sm text-muted-foreground">Saxo quotes the index only from 9:30 to 16:15 in New York, 15:30 to 22:15 in Paris: the strategy has no bar before.</p>
        </Fold>
      </Part>
    </div>
  )
}

// ── 2. the strategy ──

/** What makes the signals, in the order they are offered: another answer's fields come from its side. */
const SOURCES = [
  ['pine', 'A Pine script', 'Run as the TA engine runs a signal rule: day by day, each alert counting once its bar closed.'],
  ['journal', 'The signals WATA received', 'As the trader received them, from TradingView or from a live rule, each beside what WATA did of it.'],
  ['ta_signals', 'The signals a rule raised', 'As the TA engine journaled them, live or in shadow: no script is run again. What paper trading trades.'],
] as const

export function StrategyStep({
  draft,
  update,
  updateRule,
  scripts,
  rules,
  onRule,
  options,
  inputs,
  invalidInputs,
  setInvalidInputs,
}: {
  draft: BacktestDraft
  update: Update
  updateRule: (changes: Partial<RuleDraft>) => void
  scripts: TaScriptSummary[]
  rules: readonly TaRule[]
  onRule: (rule: TaRule) => void
  options: BacktestOptions
  inputs: ScriptInputs
  invalidInputs: Record<string, string>
  setInvalidInputs: (change: (current: Record<string, string>) => Record<string, string>) => void
}) {
  const runnable = scripts.filter((script) => script.kind !== 'library')
  return (
    <div className="space-y-5 text-sm">
      <Part title="Signals">
        <div className="grid gap-2 sm:grid-cols-3" role="radiogroup" aria-label="Signals">
          {SOURCES.map(([kind, title, description]) => (
            <label
              key={kind}
              className={cn(
                'flex cursor-pointer flex-col gap-1 rounded-xl border p-3',
                draft.sourceKind === kind ? 'border-foreground/40 bg-surface/60 accent:border-brand' : 'border-border/70',
              )}
            >
              <span className="flex items-center gap-2 font-medium">
                <input type="radio" name="source" checked={draft.sourceKind === kind} onChange={() => update({ sourceKind: kind })} />
                {title}
              </span>
              <span className="text-xs text-muted-foreground">{description}</span>
            </label>
          ))}
        </div>
      </Part>

      <label className="flex max-w-xs flex-col gap-1">
        <span className="text-xs text-text-secondary">Turbos of</span>
        <Select
          value={draft.indice}
          onChange={(event) => update({ indice: event.target.value })}
          options={options.indices.map((indice) => ({ value: indice, label: indice }))}
        />
      </label>

      <Views value={draft.sourceKind} order={SOURCES.map(([kind]) => kind)}>
        {draft.sourceKind === 'pine' ? (
          runnable.length === 0 ? (
            <Alert tone="neutral">
              <AlertDescription>No indicator or strategy to run yet: write one on the Indicators page.</AlertDescription>
            </Alert>
          ) : (
            <div className="space-y-5">
              <div className="grid gap-4 sm:grid-cols-2">
                <ScriptChoice draft={draft.rule} update={updateRule} scripts={scripts} onScriptChange={() => setInvalidInputs(() => ({}))} />
              </div>
              <ScriptSettings
                draft={draft.rule}
                update={updateRule}
                inputs={inputs}
                invalidInputs={invalidInputs}
                setInvalidInputs={setInvalidInputs}
              />
              <p className="text-sm text-muted-foreground">
                Only alerts make signals: the orders of a Pine strategy() are not read. A signal reaches the trader{' '}
                {options.signal_delay.pine} s after its bar closed, which the Settings step can change.
              </p>
            </div>
          )
        ) : draft.sourceKind === 'ta_signals' ? (
          <RaisedSignals draft={draft} rules={rules} onRule={onRule} />
        ) : (
          <p className="text-sm text-muted-foreground">
            The journal of the period is read when the backtest is asked for. The scheduler’s close of the day is left out:
            each day closes at the run’s own close time.
          </p>
        )}
      </Views>
    </div>
  )
}

/** The rule whose signals are traded: its asset, bars and indice come with it, its script is not run again. */
function RaisedSignals({ draft, rules, onRule }: { draft: BacktestDraft; rules: readonly TaRule[]; onRule: (rule: TaRule) => void }) {
  const chosen = draft.fromRule
  // A rule deleted since keeps its signals: a run made again from one still names it.
  const options = [
    ...(chosen && !rules.some((rule) => rule.id === chosen.id) ? [{ value: chosen.id, label: `${chosen.name} (deleted)` }] : []),
    ...rules.map((rule) => ({ value: rule.id, label: rule.name })),
  ]
  return (
    <div className="space-y-2">
      <label className="flex max-w-md flex-col gap-1">
        <span className="text-xs text-text-secondary">The rule whose signals are traded</span>
        <Select
          value={chosen?.id ?? ''}
          onChange={(event) => {
            const rule = rules.find((entry) => entry.id === event.target.value)
            if (rule) onRule(rule)
          }}
          options={[...(chosen ? [] : [{ value: '', label: 'Choose a rule' }]), ...options]}
        />
      </label>
      <p className="text-sm text-muted-foreground">
        The signals it raised in the period are read when the backtest is asked for, each reaching the trader as the
        journal says, which the Settings step can change. Its asset and bars, of the first step, only draw the days and
        measure the edge.
      </p>
    </div>
  )
}

// ── 3. the period ──

const DAY_STATE: Record<DayState, { label: string; className: string }> = {
  ready: { label: 'turbos and bars recorded', className: 'bg-positive' },
  turbos: { label: 'turbos recorded, no bars of the asset', className: 'bg-warning' },
  bars: { label: 'bars of the asset, no turbo recorded', className: 'bg-muted-foreground/40' },
  nothing: { label: 'nothing recorded', className: 'border border-border' },
}

function isWeekend(day: string): boolean {
  const weekday = new Date(`${day}T12:00:00Z`).getUTCDay()
  return weekday === 0 || weekday === 6
}

/** What was recorded each day of the period: one square a day, weekends left out; the entry signals, received or raised. */
export function RecordedDays({ coverage, signals }: { coverage: BacktestCoverage; signals: 'received' | 'raised' | null }) {
  const days = coverage.days.filter((day) => !isWeekend(day.day) || day.turbos.long + day.turbos.short > 0)
  const counted = (name: string) => days.filter((day) => dayState(day) === name).length
  return (
    <div className="space-y-2">
      <ul className="flex flex-wrap gap-1.5" aria-label="Days of the period">
        {days.map((day) => {
          const state = DAY_STATE[dayState(day)]
          const detail = [
            `${day.turbos.long} long and ${day.turbos.short} short turbos`,
            day.asset_bars === null ? null : `${formatNumber(day.asset_bars)} bars of the asset`,
            `the recorder listened ${formatNumber(day.recorded_minutes)} min`,
            signals && day.signals !== null ? `${day.signals} signal${day.signals === 1 ? '' : 's'} of entry ${signals}` : null,
          ].filter(Boolean).join(', ')
          return (
            <li key={day.day} title={`${formatDay(day.day)}: ${state.label} (${detail})`} className={cn('size-4 rounded-[4px]', state.className)}>
              <span className="sr-only">
                {formatDay(day.day)}: {state.label} ({detail})
              </span>
            </li>
          )
        })}
      </ul>
      <ul className="flex flex-wrap gap-4 text-xs text-muted-foreground" aria-hidden>
        {Object.entries(DAY_STATE).map(([name, state]) => (
          <li key={name} className="flex items-center gap-1.5">
            <span className={cn('size-3 rounded-[3px]', state.className)} />
            {state.label}: {counted(name)}
          </li>
        ))}
      </ul>
      {!coverage.database && (
        <p className="text-sm text-warning">The database cannot be read: what the recorder kept is not known here.</p>
      )}
    </div>
  )
}

export function PeriodStep({
  draft,
  update,
  options,
  recorded,
  coverage,
  coveragePending,
}: {
  draft: BacktestDraft
  update: Update
  options: BacktestOptions
  /** Every day recorded, of the asset and the turbos chosen. */
  recorded: { from: string; to: string } | null
  coverage: BacktestCoverage | undefined
  coveragePending: boolean
}) {
  const range: DateRange = {
    from: draft.from ? new Date(`${draft.from}T12:00:00`) : null,
    to: draft.to ? new Date(`${draft.to}T12:00:00`) : null,
  }
  const ready = coverage?.days.filter((day) => dayState(day) === 'ready').length ?? 0
  const modelled = draft.turbos === 'modelled'
  const limit = periodLimit(draft, options)
  const today = todayIn(options.timezone)
  const presets = periodPresets(today, modelled ? null : recorded)
  const tradable = tradableDays(ready, periodDays(draft.from, draft.to))
  const preset = presets.find((entry) => entry.from === draft.from && entry.to === draft.to)
  const fitted = !modelled && coverage ? fittedPeriod(coverage, draft.from, draft.to) : null
  return (
    <div className="space-y-5 text-sm">
      <Part
        title="Turbos"
        description="Those the price recorder kept, or turbos made up from the index: years of days, at the cost of a model."
      >
        <div className="flex flex-wrap gap-2" role="group" aria-label="Turbos traded">
          <Button size="sm" variant={modelled ? 'outline' : 'primary'} aria-pressed={!modelled} onClick={() => update({ turbos: 'recorded' })}>
            Recorded by WATA
          </Button>
          <Button
            size="sm"
            variant={modelled ? 'primary' : 'outline'}
            aria-pressed={modelled}
            disabled={!options.turbo_model}
            onClick={() => update({ turbos: 'modelled' })}
          >
            Made up from the index
          </Button>
        </div>
        <p className="text-sm text-muted-foreground">{measureSentence(options.turbo_model)}</p>
      </Part>
      <Part
        title="Days to trade"
        description={
          modelled
            ? `Local days of ${options.timezone}, ${periodLimit(draft, options)} at most. Every day the index has prices for is traded.`
            : `Local days of ${options.timezone}, ${options.limits.period_days} at most. Only the days with recorded turbos can be traded.`
        }
      >
        <div className="flex flex-wrap items-center gap-2">
          {/* A range half chosen stays so until its end is picked: given back with an end, the calendar would start a
              range again at the next day picked, and no range of several days could be chosen. */}
          <DateRangePicker
            value={range}
            onChange={(chosen) => update({ from: chosen.from ? toIsoDay(chosen.from) : '', to: chosen.to ? toIsoDay(chosen.to) : '' })}
            placeholder="Period"
            align="start"
            locale="en-GB"
            weekStartsOn={1}
          />
          <DropdownMenu
            label="Quick ranges"
            trigger={
              <Button
                size="sm"
                variant="outline"
                aria-label={preset ? `Quick ranges: ${preset.label}` : 'Quick ranges'}
                leftIcon={<CalendarRange aria-hidden className="size-3.5" />}
                rightIcon={<ChevronDown aria-hidden className="size-3.5" />}
              >
                {preset?.label ?? 'Quick ranges'}
              </Button>
            }
            items={[{
              type: 'radio',
              label: 'Quick ranges',
              value: preset?.key ?? '',
              onValueChange: (key) => {
                const chosen = presets.find((entry) => entry.key === key)
                if (chosen) update({ from: chosen.from, to: chosen.to })
              },
              // A range longer than a run may be is said, not hidden: made-up turbos take years of days.
              options: presets.map((entry) => {
                const days = periodDays(entry.from, entry.to)
                return {
                  value: entry.key,
                  label: entry.label,
                  description: days > limit ? `${days} days: ${limit} at most${modelled ? '' : ' on recorded turbos'}` : periodLabel(entry.from, entry.to, today),
                  disabled: days > limit,
                }
              }),
            }]}
          />
        </div>
        <Fold open={!modelled}>
          {coverage ? (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <p className={cn('text-sm', !tradable.enough && 'text-warning')}>{tradable.text}</p>
                {fitted && (
                  <Button size="sm" variant="outline" leftIcon={<FoldHorizontal aria-hidden className="size-3.5" />} onClick={() => update(fitted)}>
                    Fit to the recorded days, {periodLabel(fitted.from, fitted.to, today)}
                  </Button>
                )}
              </div>
              <RecordedDays
                coverage={coverage}
                signals={draft.sourceKind === 'journal' ? 'received' : draft.sourceKind === 'ta_signals' ? 'raised' : null}
              />
            </div>
          ) : (
            coveragePending && <p className="text-sm text-muted-foreground">Reading what was recorded…</p>
          )}
        </Fold>
      </Part>
    </div>
  )
}

// ── 4. the settings ──

const GROUP_LABEL: Record<string, { title: string; description?: string }> = {
  entries: { title: 'Which signals are taken', description: 'The trader’s checks on an entry, in its order.' },
  day: { title: 'The day' },
  exits: { title: 'Exits', description: 'The position monitor’s, on the turbo’s bid.' },
  turbo: { title: 'The turbo bought', description: 'The lowest bid in this range, among the twenty closest to their knock-out level.' },
  sizing: { title: 'Order size' },
  execution: {
    title: 'Order fills',
    description: 'Not settings of WATA: what a backtest assumes of the time things take and of what they cost.',
  },
  engine: { title: 'Script engine', description: 'The TA engine’s: each day of bars from a restart to the next.' },
}

const AGAINST = 'Set against random entries, or sweep'

/** What to know of a rule that is on, under its settings. */
function RuleHints({ rule, typed }: { rule: OwnRule; typed: (name: string) => string }) {
  const hints = ruleHints(rule, typed)
  if (hints.length === 0) return null
  return (
    <ul className="flex flex-col gap-1 text-sm text-muted-foreground" aria-label={RULE_TITLE[rule]}>
      {hints.map((hint) => (
        <li key={hint.text} className={cn(hint.tone === 'warning' && 'text-warning')}>{hint.text}</li>
      ))}
    </ul>
  )
}

/** What WATA's own orders took and cost, and those values put in the form at a click. */
function ExecutionMeasured({ draft, update, fields }: { draft: BacktestDraft; update: Update; fields: readonly BacktestField[] }) {
  const measuredQuery = useQuery({ queryKey: ['backtest-execution'], queryFn: api.backtestExecution, staleTime: 300_000 })
  const measured = measuredQuery.data
  if (!measured) return null
  const changes = executionChanges(measured, draft.sourceKind, fields.map((field) => field.name))
  const already = Object.entries(changes).every(([name, value]) => draft.changes[name] === value)
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg bg-foreground/[0.03] px-3 py-2 text-sm">
      <span className="min-w-0 flex-1 text-muted-foreground">{executionSentence(measured, draft.sourceKind)}</span>
      {Object.keys(changes).length > 0 && (
        <Button size="sm" variant="outline" disabled={already} onClick={() => update({ changes: { ...draft.changes, ...changes } })}>
          {already ? 'Measured values in use' : 'Use the measured values'}
        </Button>
      )}
    </div>
  )
}

export function SettingsStep({
  draft,
  update,
  options,
  meta,
}: {
  draft: BacktestDraft
  update: Update
  options: BacktestOptions
  meta: readonly IPineInput[] | null
}) {
  const groups = options.groups.filter((group) => group !== 'engine' || draft.sourceKind === 'pine')
  const setText = (field: BacktestField, text: string) => {
    const { [field.name]: _dropped, ...others } = draft.changes
    // The one setting without a default of its own is kept as typed, its default's value too.
    const dropped = field.name === MUST_BE_SAID ? text === '' : text === String(field.value)
    update({ changes: dropped ? others : { ...others, [field.name]: text } })
  }
  const typed = typedValues(draft, options.fields)
  const [search, setSearch] = useState('')
  // While those changed are shown alone, the settings in sight: one being typed in stays there as its text goes by the
  // value it had, and only "put it back" takes it away. Null while every setting is shown.
  const [inSight, setInSight] = useState<ReadonlySet<string> | null>(null)
  const changedOnly = inSight !== null
  const keepInSight = (field: BacktestField, kept: boolean) =>
    setInSight((before) => before && new Set([...[...before].filter((name) => name !== field.name), ...(kept ? [field.name] : [])]))
  const titleOf = (group: string) => GROUP_LABEL[group]?.title ?? group
  const isChanged = (field: BacktestField) => field.name in draft.changes
  const parts = groups.map((group) => {
    const all = options.fields.filter((field) => field.group === group && settingShown(field.name, typed))
    const fields = all.filter(
      (field) => (!inSight || inSight.has(field.name) || isChanged(field)) && matches(searchedAs(field, titleOf(group)), search),
    )
    return { group, fields, whole: fields.length === all.length, changed: all.filter(isChanged).length }
  })
  const changed = parts.reduce((count, part) => count + part.changed, 0)
  const setAgainst = !changedOnly && matches(`${AGAINST} repetitions seed draws several values walk-forward axis`, search)
  return (
    <div className="space-y-7 text-sm">
      <FilterBar
        label="Find a setting"
        end={
          <Switch
            label={`Changed only (${changed})`}
            checked={changedOnly}
            onChange={(on) => setInSight(on ? new Set(Object.keys(draft.changes)) : null)}
            className="gap-2"
          />
        }
      >
        <Input
          type="search"
          aria-label="Search the settings"
          placeholder="Search the settings…"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          className="w-72 max-w-full"
        />
      </FilterBar>
      {parts.every(({ fields }) => fields.length === 0) && !setAgainst && (
        <EmptyText>{changedOnly && changed === 0 ? 'Nothing is changed: every setting is as WATA has it live.' : 'No setting of that name here.'}</EmptyText>
      )}
      {parts.filter(({ fields }) => fields.length > 0).map(({ group, fields, whole }) => (
        <Part key={group} title={titleOf(group)} description={GROUP_LABEL[group]?.description}>
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {fields.map((field) => {
              const said = field.name === MUST_BE_SAID
              const text = draft.changes[field.name] ?? (said ? '' : String(field.value))
              const error = isChanged(field) ? fieldError(field, text) : null
              return (
                <label key={field.name} className="flex flex-col gap-1">
                  <span className="text-xs text-text-secondary">
                    {field.label}
                    {field.unit && field.kind !== 'boolean' ? ` (${field.unit})` : ''}
                  </span>
                  <FieldInput
                    field={field}
                    value={text}
                    onChange={(next) => {
                      keepInSight(field, true)
                      setText(field, next)
                    }}
                  />
                  <span className={cn('text-xs', error ? 'text-negative' : 'text-muted-foreground')}>
                    {error ??
                      (said ? (
                        'To be said: 0 is the ask itself'
                      ) : isChanged(field) ? (
                        <>
                          {field.source ? 'Live' : 'By default'}: {showValue(field.value, field)}{' '}
                          <button
                            type="button"
                            className="underline underline-offset-2"
                            onClick={() => {
                              keepInSight(field, false)
                              setText(field, String(field.value))
                            }}
                          >
                            put it back
                          </button>
                        </>
                      ) : field.source ? (
                        'As live'
                      ) : field.name === 'capital' && options.capital.balance !== null ? (
                        <>
                          The backtest’s default; the live account holds {formatMoney(options.capital.balance, 'EUR')}:{' '}
                          <button
                            type="button"
                            className="underline underline-offset-2"
                            onClick={() => setText(field, String(options.capital.balance))}
                          >
                            start from it
                          </button>
                        </>
                      ) : (
                        'The backtest’s default'
                      ))}
                  </span>
                </label>
              )
            })}
          </div>
          {group === 'entries' && <RuleHints rule="limit" typed={typed} />}
          {group === 'exits' && <RuleHints rule="two_parts" typed={typed} />}
          {/* What is said of a group whole is left out while it is narrowed to what is looked for. */}
          {group === 'execution' && whole && <ExecutionMeasured draft={draft} update={update} fields={options.fields} />}
          {group === 'sizing' && whole && (
            <p className="text-sm text-muted-foreground">
              Hours and confidence bands, as the configuration sets them:{' '}
              {options.fixed.time_periods.map((period) => `${period.label || 'from'} ${String(Math.floor(period.start_minute / 60)).padStart(2, '0')}:${String(period.start_minute % 60).padStart(2, '0')} ${typedPercent(period.scale_percent)}`).join(', ') || 'none'}
              ; {options.fixed.confidence_bands.map((band) => `${band.least}–${band.below}: ${typedPercent(band.scale_percent)}`).join(', ') || 'no band'}.
            </p>
          )}
        </Part>
      ))}

      {setAgainst && (
        <Part
          title={AGAINST}
          description="Entries at random tell what the run’s own are worth. A sweep tries several values of one or two settings instead."
        >
          <Checkbox
            label="Try several values (a sweep)"
            checked={draft.sweep}
            onChange={(event) => update({ sweep: event.target.checked, axes: event.target.checked && draft.axes.length === 0 ? [{ kind: 'setting', name: 'stoploss_percent', values: '' }] : draft.axes })}
          />
          <Views value={draft.sweep ? 'sweep' : 'random'}>
            {draft.sweep ? (
              <SweepAxes draft={draft} update={update} options={options} meta={meta} />
            ) : (
              <div className="grid max-w-md gap-4 sm:grid-cols-2">
                <label className="flex flex-col gap-1">
                  <span className="text-xs text-text-secondary">Repetitions at random (0: none)</span>
                  <Input type="number" min={0} max={options.baseline.most} step={1} value={draft.repetitions} onChange={(event) => update({ repetitions: event.target.value })} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs text-text-secondary">Seed of the draws</span>
                  <Input type="number" min={0} step={1} value={draft.seed} onChange={(event) => update({ seed: event.target.value })} />
                </label>
              </div>
            )}
          </Views>
        </Part>
      )}
    </div>
  )
}

/** A name for each axis, its own while others are removed: an axis has none, and its place becomes another's. */
function useAxisNames(count: number) {
  const next = useRef(count)
  const [names, setNames] = useState<readonly number[]>(() => Array.from({ length: count }, (_, place) => place))
  return {
    nameOf: (index: number) => names[index] ?? `place-${index}`,
    added: () => setNames([...names, next.current++]),
    removed: (index: number) => setNames(names.filter((_, place) => place !== index)),
  }
}

function SweepAxes({
  draft,
  update,
  options,
  meta,
}: {
  draft: BacktestDraft
  update: Update
  options: BacktestOptions
  meta: readonly IPineInput[] | null
}) {
  const fieldId = useId()
  const { nameOf, added, removed } = useAxisNames(draft.axes.length)
  const setAxis = (index: number, changes: Partial<AxisDraft>) =>
    update({ axes: draft.axes.map((axis, place) => (place === index ? { ...axis, ...changes } : axis)) })
  const read = draft.axes.map((axis) => axisValues(axis, options.fields, meta, options.sweep.values))
  const cells = sweepCells(read.map((entry) => ({ values: 'values' in entry ? entry.values : [] })))
  return (
    <div>
      {/* Each axis with the room under it, so that a list without any takes none. */}
      <ItemList as="div">
        {draft.axes.map((axis, index) => {
          const names =
            axis.kind === 'setting'
              ? options.fields
                  .filter((field) => field.group !== 'engine' || draft.sourceKind === 'pine')
                  .map((field) => ({ value: field.name, label: field.label, keywords: [field.name] }))
              : (meta ?? []).map((input) => ({ value: input.id, label: input.title ?? input.name ?? input.id }))
          const entry = read[index]
          return (
            <div key={nameOf(index)} className="grid items-end gap-3 pb-3 sm:grid-cols-[10rem_1fr_1fr_auto]">
              <label className="flex flex-col gap-1">
                <span className="text-xs text-text-secondary">Axis {index + 1}</span>
                <Select
                  value={axis.kind}
                  onChange={(event) => setAxis(index, { kind: event.target.value === 'input' ? 'input' : 'setting', name: '' })}
                  options={[
                    { value: 'setting', label: 'A setting' },
                    ...(draft.sourceKind === 'pine' ? [{ value: 'input', label: 'An input of the script' }] : []),
                  ]}
                />
              </label>
              {/* Dozens of settings: found by typing. A label beside, not around: it would pass an option's click on to the field. */}
              <div className="flex flex-col gap-1">
                <label htmlFor={`${fieldId}-${index}`} className="text-xs text-text-secondary">
                  Which
                </label>
                <Combobox
                  id={`${fieldId}-${index}`}
                  className="w-full"
                  value={axis.name || null}
                  onChange={(value) => setAxis(index, { name: value ?? '' })}
                  options={names}
                  placeholder="Choose…"
                  searchPlaceholder="A setting or an input…"
                  emptyText="Nothing of that name."
                />
              </div>
              <label className="flex flex-col gap-1">
                <span className="text-xs text-text-secondary">Values, separated by commas</span>
                <Input value={axis.values} placeholder="-8, -12, -15" onChange={(event) => setAxis(index, { values: event.target.value })} />
                {'error' in entry && axis.values.trim() !== '' && <span className="text-xs text-negative">{entry.error}</span>}
              </label>
              <Button
                variant="ghost"
                size="sm"
                aria-label={`Remove axis ${index + 1}`}
                leftIcon={<Trash2 className="size-3.5" />}
                onClick={() => {
                  removed(index)
                  update({ axes: draft.axes.filter((_, place) => place !== index) })
                }}
              >
                Remove
              </Button>
            </div>
          )
        })}
      </ItemList>
      <FilterBar>
        {draft.axes.length < options.sweep.axes && (
          <Button
            variant="outline"
            size="sm"
            leftIcon={<Plus className="size-3.5" />}
            onClick={() => {
              added()
              update({ axes: [...draft.axes, { kind: 'setting', name: '', values: '' }] })
            }}
          >
            Add an axis
          </Button>
        )}
        <label className="flex items-center gap-2 text-xs text-text-secondary">
          Days held out
          <Select
            value={draft.heldOut}
            onChange={(event) => update({ heldOut: event.target.value })}
            options={[0.2, 0.3, 0.4, 0.5].map((share) => ({ value: String(share), label: `the last ${typedPercent(share * 100)}` }))}
          />
        </label>
        <label className="flex items-center gap-2 text-xs text-text-secondary">
          Walk-forward
          <Select value={draft.walkForward} onChange={(event) => update({ walkForward: event.target.value })} options={walkForwardChoices(draft.walkForward)} />
        </label>
        <span className="text-xs text-muted-foreground">
          {cells} combination{cells === 1 ? '' : 's'}, {options.sweep.cells} at most.
        </span>
      </FilterBar>
    </div>
  )
}

// ── 5. the review ──

/** What makes a run's signals, as the review names it. */
function signalsLabel(draft: BacktestDraft, script: TaScriptSummary | undefined): string {
  if (draft.sourceKind === 'journal') return 'The signals WATA received'
  if (draft.sourceKind === 'ta_signals') return `The signals ${draft.fromRule?.name ?? 'a rule'} raised, as the engine journaled them`
  return `${script?.name ?? 'Script'} v${draft.rule.version}${draft.fromRule ? ` (from the rule ${draft.fromRule.name})` : ''}`
}

export function ReviewStep({
  draft,
  named,
  update,
  options,
  scripts,
  coverage,
  problems,
}: {
  draft: BacktestDraft
  /** What it is called until a name is typed: a run asked again, by what was changed of it. */
  named: string
  update: Update
  options: BacktestOptions
  scripts: TaScriptSummary[]
  coverage: BacktestCoverage | undefined
  problems: string[]
}) {
  const asset = parseAsset(draft.asset)
  const script = scripts.find((entry) => entry.id === draft.rule.scriptId)
  const changes = settingChanges(changesOf(draft, options.fields), {}, options.fields)
  const ready = coverage?.days.filter((day) => dayState(day) === 'ready').length ?? null
  return (
    <div className="space-y-5 text-sm">
      <dl className="divide-y divide-border rounded-lg border border-border">
        {[
          ['Signals', signalsLabel(draft, script)],
          ['Asset', asset ? `${assetLabel(asset)} · ${barsLabel(draftBars(draft))} · ${draft.rule.side}` : '-'],
          ['Turbos of', `${draft.indice}, ${draft.turbos === 'modelled' && options.turbo_model ? `made up from ${underlyingLabel(options.turbo_model.underlying)}` : 'as recorded'}`],
          ['Period', draft.from && draft.to ? `${formatDay(draft.from)} to ${formatDay(draft.to)}${ready !== null ? `: ${ready} day${ready === 1 ? '' : 's'} can be traded` : ''}` : '-'],
          ['Against random', draft.sweep ? 'No: a sweep' : Number(draft.repetitions) > 0 ? `${draft.repetitions} repetitions` : 'No'],
        ].map(([label, value]) => (
          <div key={label} className="grid gap-1 px-3 py-2 sm:grid-cols-[9rem_1fr]">
            <dt className="text-text-secondary">{label}</dt>
            <dd className="min-w-0 break-words">{value}</dd>
          </div>
        ))}
      </dl>
      <Section title="Changed from the live settings">
        <SettingChanges label="Changed from the live settings" changes={changes} none="Nothing: WATA’s settings as they are live." />
      </Section>
      <div className="grid gap-4 sm:grid-cols-2">
        <label className="flex flex-col gap-1">
          <span className="text-xs text-text-secondary">Name (optional)</span>
          <Input
            value={draft.name ?? named}
            placeholder={named}
            maxLength={options.limits.name_length}
            onChange={(event) => update({ name: event.target.value })}
          />
          {named !== '' && draft.name === null && <span className="text-xs text-muted-foreground">Written from what you changed: type over it for a name of your own.</span>}
        </label>
        <div className="flex flex-col gap-1">
          <span className="text-xs text-text-secondary">Tags (optional)</span>
          <TagsField value={tagsOf(draft.tags)} onChange={(tags) => update({ tags: tags.join(', ') })} limits={options.limits} />
        </div>
      </div>
      {problems.length > 0 && (
        <ul className="list-disc space-y-1 pl-5 text-sm text-negative">
          {problems.map((problem) => (
            <li key={problem}>{problem}</li>
          ))}
        </ul>
      )}
      {ready === 0 && (
        <Alert tone="warning">
          <AlertDescription>
            No day of this period has turbos and bars recorded: the run would have nothing to trade. Choose days the price
            recorder ran.
          </AlertDescription>
        </Alert>
      )}
    </div>
  )
}

export function ResetLink({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <Button variant="ghost" size="sm" leftIcon={<RotateCcw className="size-3.5" />} onClick={onClick}>
      {label}
    </Button>
  )
}
