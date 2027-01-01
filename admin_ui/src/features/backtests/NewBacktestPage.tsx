import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription, AlertTitle, Button, PageHeader, Panel, QueryState, StepPanels, Stepper, useDescribeError } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import { todayIn, shiftDay } from '@/features/prices/chartData'
import { useScriptInputs } from '@/features/ta/signals/useScriptInputs'
import type { RuleDraft } from '@/features/ta/signals/ruleModel'
import { api } from '@/lib/api'
import type { BacktestOptions, BacktestRun, DataAsset, TaRule, TaScriptSummary } from '@/lib/types'

import {
  backtestProblems,
  draftOfRun,
  newBacktestDraft,
  periodDays,
  periodLimit,
  recordedPeriod,
  requestOf,
  strategyAssets,
  withRecordedDays,
  withRule,
} from './form'
import type { BacktestDraft } from './form'
import { AssetStep, PeriodStep, ResetLink, ReviewStep, SettingsStep, StrategyStep } from './formSteps'
import { runParents } from './paperModel'
import { BacktestsDisabled } from './parts'
import { nameAgain } from './runName'

const STEPS = [
  { title: 'Asset', description: 'and its bars' },
  { title: 'Strategy', description: 'what makes the signals' },
  { title: 'Period', description: 'days recorded' },
  { title: 'Settings', description: 'WATA’s rules' },
  { title: 'Review' },
]

/** Where a run asked again opens: what is changed of it is, nearly always, a setting. */
const SETTINGS = 3

/** The days a draft can be traded on, all of them. */
function recordedDays(draft: BacktestDraft, assets: readonly DataAsset[], options: BacktestOptions) {
  return recordedPeriod(assets, draft, options.timezone, options.limits.period_days)
}

/** A script asked for by its page (?script=<id>&version=<n>): one that runs, at a version it has. */
interface AskedScript {
  id: string | null
  version: number | null
}

function initialDraft(
  options: BacktestOptions,
  scripts: TaScriptSummary[],
  assets: DataAsset[],
  timezone: string,
  again: BacktestRun | undefined,
  rule: TaRule | undefined,
  asked: AskedScript = { id: null, version: null },
): BacktestDraft {
  if (again) return draftOfRun(again, options)
  const today = todayIn(timezone)
  const asset = strategyAssets(assets).find((entry) => entry.value.startsWith('capital/'))?.value ?? strategyAssets(assets)[0]?.value ?? ''
  const runnable = scripts.filter((entry) => entry.kind !== 'library')
  const script = runnable.find((entry) => entry.id === asked.id) ?? runnable[0]
  const draft = newBacktestDraft(options, script, asset, { from: shiftDay(today, -6), to: today })
  const version = script && script.id === asked.id && asked.version && script.versions.some((entry) => entry.number === asked.version) ? asked.version : null
  const pinned = version ? { ...draft, rule: { ...draft.rule, version } } : draft
  const made = rule ? withRule(pinned, rule) : pinned
  // Every day recorded: a result on fewer than twenty is not to be believed. A week while none is known.
  return { ...made, ...recordedDays(made, assets, options) }
}

export function NewBacktestPage() {
  const { timezone, backtests_enabled: enabled } = useSession()
  const navigate = useNavigate()
  const describe = useDescribeError()
  const [params] = useSearchParams()
  const againId = params.get('again')
  const ruleId = params.get('rule')
  const asked: AskedScript = { id: params.get('script'), version: Number(params.get('version')) || null }

  const optionsQuery = useQuery({ queryKey: ['backtest-options'], queryFn: api.backtestOptions, enabled, staleTime: 60_000 })
  const scriptsQuery = useQuery({ queryKey: ['ta-scripts'], queryFn: api.taScripts, enabled })
  const rulesQuery = useQuery({ queryKey: ['ta-rules'], queryFn: api.taRules, enabled })
  const assetsQuery = useQuery({ queryKey: ['data-assets', 'all'], queryFn: () => api.dataAssets('all'), enabled })
  const againQuery = useQuery({
    queryKey: ['backtest', againId],
    queryFn: () => api.backtest(againId as string),
    enabled: enabled && againId !== null,
  })
  const options = optionsQuery.data
  const scripts = scriptsQuery.data?.items
  const assets = assetsQuery.data?.items
  const rules = rulesQuery.data?.rules ?? []
  const loaded = options && scripts && assets && (againId === null || againQuery.data) && (ruleId === null || rulesQuery.data)

  const [draft, setDraft] = useState<BacktestDraft | null>(null)
  const firstStep = againId ? SETTINGS : 0
  const [step, setStep] = useState(firstStep)
  const [invalidInputs, setInvalidInputs] = useState<Record<string, string>>({})
  /** The form as the address asks for it: of a run made again, of a rule or a script, or new. */
  const begin = () => {
    if (!loaded) return
    setDraft(initialDraft(options, scripts, assets, timezone, againQuery.data, rules.find((rule) => rule.id === ruleId), asked))
  }
  // Made once everything it is made of has arrived: set while rendering, as React's own guide does it.
  if (draft === null && loaded) begin()
  const change = (made: (current: BacktestDraft) => BacktestDraft) =>
    setDraft((current) => (current && assets && options ? withRecordedDays(current, made(current), (of) => recordedDays(of, assets, options)) : current))
  const update = (changes: Partial<BacktestDraft>) => change((current) => ({ ...current, ...changes }))
  const updateRule = (changes: Partial<RuleDraft>) => change((current) => ({ ...current, rule: { ...current.rule, ...changes } }))

  const inputs = useScriptInputs(draft?.sourceKind === 'pine' ? (draft?.rule.scriptId ?? '') : '', draft?.rule.version ?? 1)
  const periodOk = Boolean(draft && draft.from && draft.to && draft.to >= draft.from && options && periodDays(draft.from, draft.to) <= periodLimit(draft, options))
  // The rule whose signals are counted each day, for a run of them.
  const countedRule = draft?.sourceKind === 'ta_signals' ? draft.fromRule?.id : undefined
  const coverageQuery = useQuery({
    queryKey: ['backtest-coverage', draft?.from, draft?.to, draft?.indice, draft?.asset, draft?.sourceKind, countedRule],
    queryFn: () =>
      api.backtestCoverage({
        from: draft!.from, to: draft!.to, indice: draft!.indice, asset: draft!.asset || undefined, source: draft!.sourceKind,
        rule: countedRule,
      }),
    // Made-up turbos are made on any day of the index: nothing recorded to count. Once the asset is chosen, not at each
    // one tried: every day recorded is many to count.
    enabled: enabled && periodOk && draft?.turbos !== 'modelled' && step > 0,
    staleTime: 60_000,
  })

  const again = againQuery.data
  // A run asked again is named by what was changed of it, until a name is typed.
  const named = again && draft && options && scripts ? nameAgain(again, draftOfRun(again, options), draft, options, inputs.meta, scripts) : ''

  const create = useAction({
    mutationFn: () => api.createBacktest(requestOf({ ...draft!, name: draft!.name?.trim() || named }, options!, inputs.meta)),
    invalidates: [['backtests']],
    failure: 'inline',
    onSuccess: (run) => void navigate(`/backtests/${run.id}`),
  })

  const problems = draft && options ? [
    ...backtestProblems(draft, options, inputs.meta),
    ...(Object.keys(invalidInputs).length > 0 ? ['An input holds a value its type does not take.'] : []),
  ] : []

  return (
    <>
      <PageHeader
        title={againId ? 'Run again with changes' : 'New backtest'}
        description={
          againId
            ? 'Everything this run was asked, to change before it is traded again. The run itself stays as it is.'
            : 'A strategy traded on the turbos the price recorder kept, as the trader and the position monitor trade.'
        }
        parents={againId ? [...runParents(again), { label: again?.name ?? 'The run', href: `/backtests/${againId}` }] : undefined}
      />
      {!enabled ? (
        <BacktestsDisabled />
      ) : (
        <QueryState
          isPending={!loaded}
          error={optionsQuery.error ?? scriptsQuery.error ?? assetsQuery.error ?? againQuery.error}
          hasData={draft !== null}
        >
          {draft && options && scripts && assets && (
            <Panel>
              <div className="space-y-6">
                {/* Each step has something in it from the start, and the last says what is missing: any can be gone to. */}
                <Stepper steps={STEPS} current={step} onStepChange={setStep} navigable="all" />
                <StepPanels current={step}>
                  <AssetStep
                    draft={draft}
                    update={update}
                    updateRule={updateRule}
                    assets={assets}
                    rules={rules}
                    onRule={(rule) => change((current) => withRule(current, rule))}
                  />
                  <StrategyStep
                    draft={draft}
                    update={update}
                    updateRule={updateRule}
                    scripts={scripts}
                    rules={rules}
                    onRule={(rule) => change((current) => withRule(current, rule))}
                    options={options}
                    inputs={inputs}
                    invalidInputs={invalidInputs}
                    setInvalidInputs={setInvalidInputs}
                  />
                  <PeriodStep
                    draft={draft}
                    update={update}
                    options={options}
                    recorded={recordedDays(draft, assets, options)}
                    coverage={coverageQuery.data}
                    coveragePending={coverageQuery.isFetching}
                  />
                  <SettingsStep draft={draft} update={update} options={options} meta={inputs.meta} />
                  <ReviewStep
                    draft={draft}
                    named={named}
                    update={update}
                    options={options}
                    scripts={scripts}
                    coverage={coverageQuery.data}
                    problems={problems}
                  />
                </StepPanels>
                {create.error && (
                  <Alert tone="danger" role="alert">
                    <AlertTitle>Not asked for</AlertTitle>
                    <AlertDescription>{describe(create.error)}</AlertDescription>
                  </Alert>
                )}
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <ResetLink
                    label={againId ? 'Clear the changes' : 'Clear the form'}
                    onClick={() => {
                      begin()
                      setInvalidInputs({})
                      setStep(firstStep)
                    }}
                  />
                  <div className="flex gap-2">
                    <Button variant="ghost" size="sm" disabled={step === 0} onClick={() => setStep(step - 1)}>
                      Back
                    </Button>
                    {step < STEPS.length - 1 ? (
                      <Button size="sm" onClick={() => setStep(step + 1)}>
                        Next
                      </Button>
                    ) : (
                      <Button size="sm" disabled={problems.length > 0} pending={create.isPending} onClick={() => create.mutate()}>
                        {draft.sweep ? 'Start the sweep' : 'Start the backtest'}
                      </Button>
                    )}
                  </div>
                </div>
              </div>
            </Panel>
          )}
        </QueryState>
      )}
    </>
  )
}
