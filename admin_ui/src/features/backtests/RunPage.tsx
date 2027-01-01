import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  AlertTitle,
  TabPanel,
  Tabs,
  Badge,
  Button,
  ButtonLink,
  cn,
  Columns,
  ErrorText,
  FollowEnd,
  formatDay,
  formatMoney,
  formatPercent,
  Input,
  PageHeader,
  Panel,
  ProgressBar,
  QueryState,
  landOn,
  ScrollProgressNav,
  Dialog,
  SplitButton,
  useMainScroll,
  useToast,
  WorkState,
} from 'ioiti-ui'
import type { SplitButtonOption } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { RouterLink } from 'ioiti-ui/react-router'
import { Flag, Layers, Layers2, Moon, Pencil, Radar, RotateCcw, SlidersHorizontal, Sparkles, Square, Star, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { PageGroup } from '@/components/PageGroup'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict } from '@/features/agent/AgentVerdict'
import { NEW, withAgent } from '@/features/agent/model'
import { useSession } from '@/features/auth/auth-context'
import { ApplyCard } from '@/features/config/ApplyCard'
import { partnersPath } from '@/features/portfolios/portfolios'
import { useLuxAlgoStatus } from '@/features/ta/luxalgo/useLuxAlgo'
import { api, ApiError, isNotFound } from '@/lib/api'
import type { BacktestMoney, BacktestRun, BacktestRunListed, BacktestSummary, ConfigSaved } from '@/lib/types'

import {
  daysSentence,
  isActive,
  progressSentence,
  remakable,
  RUN_NOT_FOUND,
  sourceLabel,
  STATE_LABEL,
} from './model'
import { ApplyToLiveDialog } from './ApplyToLiveDialog'
import { configurationHref, configurationKey, replacedOf } from './configurations'
import { EdgePanel } from './EdgePanel'
import { BacktestsDisabled, OwnRuleBadges, StateBadge } from './parts'
import { useRemoveRuns } from './pending-removals-context'
import { useSetFavourites } from './useFavourites'
import { ReconciliationPanel } from './ReconciliationPanel'
import { BreakdownsPanel, CurvesPanel, RunKpis, TrustPanel, WhyPanel } from './runPanels'
import { DaysTable, SignalsTable, TradesTable } from './runTables'
import { ModelCheckPanel } from './ModelCheckPanel'
import { paperRunLine, runParents } from './paperModel'
import { choiceTrust } from './robustness'
import { PropFirmPanel } from './PropFirmPanel'
import { ProjectionPanel } from './ProjectionPanel'
import { sizesPath } from './sizes'
import { RULE_TITLE } from './ownRules'
import { switchable, twinPath, twinTitle } from './twins'
import { TwinsPanel } from './TwinsPanel'
import { StressPanel } from './StressPanel'
import { AutopsyPanel } from './AutopsyPanel'
import { CapsPanel } from './CapsPanel'
import { ChoicePanel, SweepPanel } from './SweepPanel'
import { TagsField } from './TagsField'
import { RunFacts } from './RunFacts'
import { VerdictPanel } from './VerdictPanel'
import { RunPeekLink } from './RunPeek'

/** Where a part of the page starts when the nav leads to it: below the nav, which stays at the top (with the shell's own margin). */
const ANCHORED = 'scroll-mt-10 sm:scroll-mt-8'

/** A part of a done run's page: a panel, or what stands for one. */
type PartId =
  | 'verdict' | 'figures' | 'curves' | 'pace'
  | 'trust' | 'reconciliation' | 'edge' | 'stress' | 'model-check'
  | 'why' | 'breakdowns' | 'autopsy' | 'twins' | 'caps'
  | 'propfirms' | 'tables' | 'setup'

/** What the page's nav lists, each an anchor. */
interface Listed<Id extends string = string> {
  id: Id
  label: string
}

interface RunGroup extends Listed {
  parts: Listed<PartId>[]
}

/** A run judged by its checks: one made by itself, not one made to judge another. */
function isJudged(run: BacktestRun): boolean {
  return !run.stress_of && !run.noise_of && !run.model_check_of && !run.forward_of && !run.calibrated_of
}

/**
 * The parts of a done run's page by the question they answer, in the order they are drawn: what it made, once it is said
 * whether to believe it; what says so; why it made that; then everything one by one.
 */
function runGroups(run: BacktestRun, luxalgo: boolean): RunGroup[] {
  if (run.status.state !== 'done' || run.kind !== 'run' || !run.summary?.figures || !run.summary.money) return []
  const judged = isJudged(run)
  const when = (is: boolean, id: PartId, label: string): Listed<PartId>[] => (is ? [{ id, label }] : [])
  return [
    {
      id: 'result',
      label: 'The result',
      parts: [
        ...when(judged, 'verdict', 'Verdict'),
        { id: 'figures', label: 'Figures' },
        { id: 'curves', label: 'Day after day' },
        ...when(projectable(run), 'pace', 'At this pace'),
      ],
    },
    {
      id: 'evidence',
      label: 'The evidence',
      parts: [
        { id: 'trust', label: 'Trust' },
        ...when(run.request.source.kind === 'journal', 'reconciliation', 'Real trades'),
        { id: 'edge', label: 'Edge' },
        { id: 'stress', label: 'Stress' },
        ...when(hasModelCheck(run), 'model-check', 'Made-up turbos'),
      ],
    },
    {
      id: 'reasons',
      label: 'Why',
      parts: [
        { id: 'why', label: 'Its signals' },
        { id: 'breakdowns', label: 'Where it comes from' },
        // A day on paper has none of these: too few trades to test a cut, and no twin of its own.
        ...when(judged && !run.paper, 'autopsy', 'Winners and losers'),
        ...when(switchable(run), 'twins', 'With and without'),
        ...when(judged && !run.paper, 'caps', 'The day’s caps'),
      ],
    },
    {
      id: 'detail',
      label: 'The detail',
      parts: [
        ...when(luxalgo && judged, 'propfirms', 'Funded challenges'),
        { id: 'tables', label: 'Trades, signals, days' },
        { id: 'setup', label: 'What it ran' },
      ],
    },
  ]
}

/** The parts of a done sweep's page. */
function sweepParts(run: BacktestRun): Listed[] {
  const summary = run.summary
  if (run.status.state !== 'done' || run.kind !== 'sweep' || !summary) return []
  const choosing = !run.stress_of && !run.noise_of && (choiceTrust(summary).length > 0 || summary.walk_forward !== undefined)
  return [
    ...(isJudged(run) ? [{ id: 'verdict', label: 'Verdict' }] : []),
    { id: 'sweep', label: 'Combinations' },
    ...(choosing ? [{ id: 'choice', label: 'Choosing' }] : []),
    { id: 'setup', label: 'What it ran' },
  ]
}

/** As the nav at the top of the page shows them: numbered, each a link to its place (`#edge`), which can be opened in another tab. */
function numbered(parts: readonly Listed[]) {
  return parts.map(({ id, label }, index) => ({ id, label, index: String(index + 1).padStart(2, '0'), href: `#${id}` }))
}

/** As the list beside the page shows them: each group, its parts set in under it. */
function outlined(groups: readonly RunGroup[]) {
  return groups.flatMap((group) => [
    { id: group.id, label: group.label, level: 2, href: `#${group.id}` },
    ...group.parts.map(({ id, label }) => ({ id, label, level: 3, href: `#${id}` })),
  ])
}

/** A run whose days are worth drawing forward: not a day on paper (one day), not a model check (made-up turbos set against recorded ones). */
function projectable(run: BacktestRun): boolean {
  return !run.paper?.day && !run.model_check_of
}

/** A finished run of a Pine script made by itself, or one of its other sizes: the server says the same (internal/admin/backtests/sizes.go). */
function sizeable(run: BacktestRun): boolean {
  return run.request.source.kind === 'pine' && switchable(run)
}

/** As ModelCheckPanel shows itself: on a model check, or on a run of the recorded turbos. */
function hasModelCheck(run: BacktestRun): boolean {
  return Boolean(run.model_check_of) || (run.turbos ?? 'recorded') === 'recorded'
}

/** A run that waits or runs: its place in line, then how far it is, which fills to its end as it ends well (WorkState). */
function Progress({ run }: { run: BacktestRun }) {
  // A phase of one step says nothing of how far it is: the bar then says that it works, without a share.
  const progress = run.progress && run.progress.total > 1 ? run.progress : null
  return (
    <Panel title={run.status.state === 'queued' ? 'Waiting its turn' : 'Running'}>
      <div className="flex flex-col gap-3 text-sm">
        {run.status.state === 'queued' ? (
          <p>One backtest runs at a time: this one is number {run.position ?? '?'} in line.</p>
        ) : (
          <ProgressBar label={progressSentence(run.progress)} value={progress?.done} max={progress?.total} className="max-w-md" />
        )}
        {run.lines.length > 0 && (
          // Its last line in sight as they come, until one reads further up.
          <div className="max-h-40 overflow-auto">
            <FollowEnd of={run.id}>
              <pre className="whitespace-pre-wrap font-mono text-xs text-muted-foreground">{run.lines.join('\n')}</pre>
            </FollowEnd>
          </div>
        )}
      </div>
    </Panel>
  )
}

// The tables of a run: each tab has its address (`?tab=`), and can be opened in another tab.
const TABLES = ['trades', 'signals', 'days'] as const
type Table = (typeof TABLES)[number]

function tableOf(value: string | null): Table {
  return TABLES.find((table) => table === value) ?? 'trades'
}

/** The address of a table of the run, as a tab's link: the first one is the run's own address. */
function tableHref(table: Table): string {
  return table === 'trades' ? '?' : `?tab=${table}`
}

export function RunPage() {
  const { runId = '' } = useParams()
  const { timezone, backtests_enabled: enabled } = useSession()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [params, setParams] = useSearchParams()
  const { hash } = useLocation()
  const tab = tableOf(params.get('tab'))
  // Going through the tables does not leave as many steps to go back through.
  const setTab = (next: string) => {
    const table = tableOf(next)
    setParams(table === 'trades' ? {} : { tab: table }, { replace: true })
  }
  const removeRuns = useRemoveRuns()
  const [renaming, setRenaming] = useState(false)
  const [name, setName] = useState('')
  const [tags, setTags] = useState<string[]>([])
  const toast = useToast()
  // Its settings applied to WATA: the dialog, then what the save did, until dismissed.
  const [applying, setApplying] = useState(false)
  const [applied, setApplied] = useState<ConfigSaved | null>(null)
  const appliedCatalog = useQuery({ queryKey: ['config-catalog'], queryFn: api.configCatalog, enabled: !!applied, staleTime: Infinity })

  const runQuery = useQuery({
    queryKey: ['backtest', runId],
    queryFn: () => api.backtest(runId),
    enabled,
    refetchInterval: (query) => (query.state.data && isActive(query.state.data.status.state) ? 2_000 : false),
  })
  const run = runQuery.data
  const done = run?.status.state === 'done'
  const single = done && run?.kind === 'run'
  const optionsQuery = useQuery({ queryKey: ['backtest-options'], queryFn: api.backtestOptions, enabled, staleTime: 60_000 })
  const fields = optionsQuery.data?.fields ?? []
  const daysQuery = useQuery({ queryKey: ['backtest-days', runId], queryFn: () => api.backtestDays(runId), enabled: done, staleTime: Infinity })
  const tradesQuery = useQuery({ queryKey: ['backtest-trades', runId], queryFn: () => api.backtestTrades(runId), enabled: single, staleTime: Infinity })
  const signalsQuery = useQuery({ queryKey: ['backtest-signals', runId], queryFn: () => api.backtestSignals(runId), enabled: single, staleTime: Infinity })

  const cancel = useAction({ mutationFn: () => api.cancelBacktest(runId), invalidates: [['backtest', runId]] })
  const reference = useMutation({
    mutationFn: () => api.setBacktestReference(runId),
    onSuccess: (paper) => queryClient.setQueryData(['backtest-paper'], paper),
  })
  const rename = useAction({
    mutationFn: () => api.renameBacktest(runId, { name, tags }),
    invalidates: [['backtest', runId]],
    failure: 'inline',
    onSuccess: () => setRenaming(false),
  })
  // Among the favourites, or out of them: the list's filter keeps them.
  const { mutate: favour } = useSetFavourites()
  // Made again on today's code, one at a time once no other run waits: followed through the list of runs.
  const remake = useAction({
    mutationFn: () => api.remakeBacktests({ runs: [runId] }),
    invalidates: [['backtests']],
    failure: 'inline',
  })
  const listQuery = useQuery({ queryKey: ['backtests'], queryFn: api.backtests, enabled })
  // The run making this one again, while it waits or runs.
  const remaking = listQuery.data?.items.find((other) => other.remade_from === runId && isActive(other.status.state)) ?? null

  // The configuration it is of (the runs of the same things but their days): its name, its page.
  const configurationId = run && !run.paper ? (run.configuration ?? null) : null
  const configurationQuery = useQuery({
    queryKey: configurationKey(configurationId ?? ''),
    queryFn: () => api.backtestConfiguration(configurationId ?? ''),
    enabled: enabled && !!configurationId,
    staleTime: 60_000,
  })
  const configuration = configurationQuery.data?.configuration ?? null
  // The same run on bars of other sizes.
  const otherSizes = listQuery.data?.items.filter((other) => other.sizes_of === runId).length ?? 0

  const summary = run?.summary
  const money = summary?.money
  const paperLine = run ? paperRunLine(run) : null
  // LuxAlgo's prop-firm simulator, while the admin reads LuxAlgo (admin.luxalgo_enabled).
  const luxalgo = !!useLuxAlgoStatus().data?.enabled
  const groups = useMemo(() => (run ? runGroups(run, luxalgo) : []), [run, luxalgo])
  const grouped = groups.length > 0
  // At the top of the page: a run's four groups, a sweep's few parts. Beside it, where there is room: every part.
  const bar = useMemo(() => numbered(grouped ? groups : run ? sweepParts(run) : []), [grouped, groups, run])
  const outline = useMemo(() => outlined(groups), [groups])
  const scroller = useMainScroll()
  const nav = { label: 'Parts of this page', containerRef: scroller ?? undefined }

  // An address that names a part of the page (#edge) is brought to it once the run is drawn, however long that took:
  // the shell does it too, but waits for it a few seconds only.
  const drawn = bar.length > 0
  useEffect(() => {
    if (drawn && hash) landOn(document.getElementById(decodeURIComponent(hash.slice(1))), { block: 'start' })
  }, [drawn, hash])

  if (isNotFound(runQuery.error)) {
    // A configuration's nightly run, replaced by the next: its address leads to the configuration.
    const replaced = runQuery.error instanceof ApiError ? replacedOf(runQuery.error.body) : null
    if (replaced) {
      return (
        <NotFoundState
          title="Replaced by a newer nightly run"
          description={`This run of ${replaced.name ?? 'a configuration'}${replaced.to ? `, to ${formatDay(replaced.to)}` : ''}, was made again since, over more days: its configuration shows the newest.`}
          suggestions={[
            { label: replaced.name ?? 'Its configuration', href: configurationHref(replaced.configuration), description: 'Its newest result and every run of it' },
            ...RUN_NOT_FOUND.suggestions,
          ]}
        />
      )
    }
    return <NotFoundState {...RUN_NOT_FOUND} />
  }

  // The tables' tabs, as the bar and the panel under it are told them.
  const tables = [
    { id: 'trades', label: 'Trades', badge: tradesQuery.data?.items.length, href: tableHref('trades') },
    { id: 'signals', label: 'Signals', badge: signalsQuery.data?.items.length, href: tableHref('signals') },
    { id: 'days', label: 'Days', badge: daysQuery.data?.items.length, href: tableHref('days') },
  ]

  // At the foot of the page, under its progress as it runs, then under what it found.
  const setup = run && (
    <div id="setup" className={ANCHORED}>
      <RunFacts run={run} labels={fields} />
    </div>
  )

  /** What each part of a done run's page holds: which of them it has, and in which order, runGroups says. */
  const partsOf = (run: BacktestRun, summary: BacktestSummary, money: BacktestMoney): Record<PartId, ReactNode> => ({
    verdict: <VerdictPanel run={run} />,
    figures: (
      <div className="flex flex-col gap-3">
        <RunKpis summary={summary} settings={run.settings.settings} />
        <p className="text-sm text-muted-foreground">
          {daysSentence(summary.days)} Average stake {formatMoney(money.average_stake, 'EUR')}, {formatPercent(money.average_scale_percent, false, 0)} of
          what an order may use{run.settings.settings.size_to_day_loss ? ' before the day’s limit' : ''}{money.commissions ? `; ${formatMoney(money.commissions, 'EUR')} of commissions` : ''}
          {money.unfunded ? `; ${money.unfunded} entr${money.unfunded === 1 ? 'y' : 'ies'} the account could not buy a turbo for` : ''}.
        </p>
        {summary.warnings.length > 0 && (
          <Alert tone="neutral">
            <AlertTitle>What the Pine runner said</AlertTitle>
            <AlertDescription>{summary.warnings.slice(0, 5).join(' · ')}</AlertDescription>
          </Alert>
        )}
      </div>
    ),
    curves: <CurvesPanel summary={summary} />,
    pace: <ProjectionPanel run={run} />,
    trust: <TrustPanel runId={run.id} summary={summary} />,
    reconciliation: <ReconciliationPanel runId={run.id} />,
    edge: <EdgePanel runId={run.id} />,
    stress: <StressPanel run={run} />,
    'model-check': <ModelCheckPanel run={run} />,
    why: <WhyPanel summary={summary} />,
    breakdowns: <BreakdownsPanel runId={run.id} />,
    autopsy: <AutopsyPanel runId={run.id} runName={run.name} family={run.research?.family?.name ?? null} />,
    twins: <TwinsPanel run={run} />,
    caps: <CapsPanel runId={run.id} />,
    propfirms: <PropFirmPanel run={run} />,
    tables: (
      <Panel>
        <Tabs tabs={tables} value={tab} onChange={setTab} linkComponent={RouterLink} renderContent={false} />
        <TabPanel tabs={tables} value={tab} className="pt-4">
          {tab === 'trades' && (
            <QueryState query={tradesQuery}>
              {({ items }) => <TradesTable runId={run.id} trades={items} timezone={timezone} />}
            </QueryState>
          )}
          {tab === 'signals' && (
            <QueryState query={signalsQuery}>
              {({ items }) => <SignalsTable runId={run.id} signals={items} timezone={timezone} />}
            </QueryState>
          )}
          {tab === 'days' && (
            <QueryState query={daysQuery}>
              {({ items }) => <DaysTable runId={run.id} days={items} turbos={run.turbos} />}
            </QueryState>
          )}
        </TabPanel>
      </Panel>
    ),
    setup: <RunFacts run={run} labels={fields} />,
  })

  // What else can be done with the run, behind the chevron of "Run again with changes".
  const runActions = (shown: BacktestRun): SplitButtonOption[] => {
    const done = shown.kind === 'run' && shown.status.state === 'done'
    const options: SplitButtonOption[] = []
    // A rule WATA does not trade by: its trades are no measure of what a rule of WATA's makes, live or on paper.
    const own = shown.own_rules?.length ? `Not this run: WATA does not trade by “${shown.own_rules.map((rule) => RULE_TITLE[rule]).join('”, “')}”` : null
    // Its script, inputs, alerts and bars made a signal rule, in shadow: reviewed in the rule's dialog first.
    if (done && shown.request.source.kind === 'pine' && !shown.stress_of && !shown.model_check_of) {
      options.push({
        value: 'rule',
        label: 'Make a shadow rule',
        description: own ? 'Its signals alone: a rule’s paper days have no exit in two parts nor limit' : undefined,
        icon: <Radar />,
        href: `/ta/signals?from-run=${shown.id}`,
      })
    }
    if (done && shown.source.from_rule && shown.source.kind === 'pine') {
      options.push({
        value: 'reference',
        label: reference.isSuccess ? 'The rule’s reference' : 'Set as the rule’s reference',
        description: own ?? `The run the paper days of ${shown.source.from_rule.name} are set against`,
        icon: <Flag />,
        disabled: !!own || reference.isSuccess || reference.isPending,
        onSelect: () => reference.mutate(),
      })
    }
    // A replay of the signals WATA received (not a paper day of its own): the live settings' reference.
    if (done && shown.source.kind === 'journal' && !shown.paper) {
      options.push({
        value: 'live-reference',
        label: reference.isSuccess ? 'The live reference' : 'Set as the live reference',
        description: own ?? 'The run the paper days of the signals received, and WATA’s real days, are set against',
        icon: <Flag />,
        disabled: !!own || reference.isSuccess || reference.isPending,
        onSelect: () => reference.mutate(),
      })
    }
    // The same on smaller and larger bars, set side by side: of a run made by itself, or of one of its sizes.
    if (sizeable(shown)) {
      options.push({
        value: 'sizes',
        label: 'On other bar sizes',
        description: 'The same script, days and settings on smaller and larger bars, side by side',
        icon: <Layers />,
        href: sizesPath(shown.id),
      })
    }
    // Another strategy beside it on one account, looked for among those that were backtested.
    if (shown.configuration && !shown.paper && shown.kind === 'run') {
      options.push({
        value: 'partners',
        label: 'What would complement it?',
        description: 'Which configurations make something of the sessions it does not win',
        icon: <Layers2 />,
        href: partnersPath({ base: shown.configuration }),
      })
    }
    // Its configuration made again after each trading day: switched on from the configuration's page.
    if (shown.configuration && !shown.paper && shown.kind === 'run') {
      options.push({
        value: 'nightly',
        label: 'Make it again each evening…',
        description: 'Its configuration, its days stretched to the day just over after each trading day',
        icon: <Moon />,
        href: `${configurationHref(shown.configuration)}?nightly=open`,
      })
    }
    options.push({
      value: 'rename',
      label: 'Rename',
      icon: <Pencil />,
      onSelect: () => {
        setName(shown.name)
        setTags(shown.tags)
        setRenaming(true)
      },
    })
    // A paper report is WATA's to keep: made again after each finished day, the older removed.
    if (!isActive(shown.status.state) && !shown.paper?.report) {
      options.push({
        value: 'remove',
        label: 'Remove',
        description: 'Gone at once, with a few seconds to undo it',
        icon: <Trash2 />,
        tone: 'danger',
        onSelect: () => {
          removeRuns([{ id: shown.id, name: shown.name }])
          navigate(shown.paper ? '/backtests/paper' : '/backtests')
        },
      })
    }
    return options
  }

  return (
    <>
      <PageHeader
        // While it is read, the name of the row that led here stands there.
        title={run?.name ?? (runQuery.isLoading ? undefined : 'Backtest')}
        description={run ? `${sourceLabel(run)} · ${formatDay(run.from)} to ${formatDay(run.to)}` : undefined}
        parents={[...runParents(run), ...(configuration ? [{ label: configuration.name, href: configurationHref(configuration.id) }] : [])]}
        actions={
          run && (
            <>
              {/* A paper run is kept by paper trading, not in the list of runs: not one of the favourites. */}
              {!run.paper && (
                <Button
                  size="sm"
                  variant="outline"
                  aria-pressed={Boolean(run.favourite)}
                  leftIcon={<Star className={cn('size-3.5', run.favourite && 'fill-current text-warning')} aria-hidden />}
                  onClick={() => favour({ ids: [run.id], favourite: !run.favourite })}
                >
                  {run.favourite ? 'Remove from favourites' : 'Add to favourites'}
                </Button>
              )}
              <ButtonLink href={withAgent(params, NEW)} size="sm" variant="outline" leftIcon={<Sparkles className="size-3.5" />}>
                Ask the AI agent
              </ButtonLink>
              {/* A finished run of one combination, not a day on paper: its settings may become WATA's. */}
              {single && !run.paper && (
                <Button size="sm" variant="outline" leftIcon={<SlidersHorizontal className="size-3.5" />} onClick={() => setApplying(true)}>
                  Apply to WATA
                </Button>
              )}
              {/* Urgent, so never in a menu. */}
              {isActive(run.status.state) && (
                <Button variant="outline" size="sm" leftIcon={<Square className="size-3.5" />} pending={cancel.isPending} onClick={() => cancel.mutate()}>
                  Stop
                </Button>
              )}
              <SplitButton
                size="sm"
                variant="primary"
                label="Run again with changes"
                href={`/backtests/new?again=${run.id}`}
                linkComponent={RouterLink}
                icon={<RotateCcw className="size-3.5" aria-hidden />}
                menuLabel="More actions on this run"
                options={runActions(run)}
              />
            </>
          )
        }
      />
      {run && <AgentSheet subject={{ kind: 'run', id: run.id, label: run.name }} />}
      {run && single && !run.paper && (
        <ApplyToLiveDialog
          run={run}
          open={applying}
          onClose={() => setApplying(false)}
          onSaved={(saved) => {
            setApplying(false)
            setApplied(saved)
            toast({
              title: 'Saved in config.json',
              description: `Previous version kept as ${saved.backup}. Each service named applies it at its next start.`,
              tone: 'success',
            })
            // The Configuration page holds the file's revision: it must read the new one, or its next save is refused.
            for (const key of ['config', 'config-backups', 'config-history', 'session', 'backtest-options', 'backtest-to-live']) {
              void queryClient.invalidateQueries({ queryKey: [key] })
            }
          }}
        />
      )}
      {applied && appliedCatalog.data && (
        <div className="mb-4">
          <ApplyCard catalog={appliedCatalog.data} saved={applied} onDismiss={() => setApplied(null)} />
        </div>
      )}
      {!enabled ? (
        <BacktestsDisabled />
      ) : (
        <QueryState query={runQuery}>
          {(run) => (
            <div className="flex flex-col gap-6">
              <div className="flex flex-wrap items-center gap-2">
                <StateBadge status={run.status} />
                {run.kind === 'sweep' && <Badge tone="neutral">{run.stress_of ? 'Stress' : run.noise_of ? 'Fill noise' : 'Sweep'}</Badge>}
                {run.turbos === 'modelled' && <Badge tone="warning">Modelled turbos</Badge>}
                <OwnRuleBadges run={run} />
                {run.model_check_of && <Badge tone="neutral">Model check</Badge>}
                {run.stress_of && (
                  <RunPeekLink id={run.stress_of} className="text-sm font-medium underline-offset-4 hover:underline">
                    The run it stresses
                  </RunPeekLink>
                )}
                {run.noise_of && (
                  <RunPeekLink id={run.noise_of} className="text-sm font-medium underline-offset-4 hover:underline">
                    The run whose fills it moves
                  </RunPeekLink>
                )}
                {run.model_check_of && (
                  <RunPeekLink id={run.model_check_of} className="text-sm font-medium underline-offset-4 hover:underline">
                    The run it checks
                  </RunPeekLink>
                )}
                {run.forward_of && <Badge tone="neutral">Forward check</Badge>}
                {run.forward_of && (
                  <RunPeekLink id={run.forward_of} className="text-sm font-medium underline-offset-4 hover:underline">
                    The candidate it judges on later days
                  </RunPeekLink>
                )}
                {run.calibrated_of && <Badge tone="neutral">Calibrated on live</Badge>}
                {run.calibrated_of && (
                  <RunPeekLink id={run.calibrated_of} className="text-sm font-medium underline-offset-4 hover:underline">
                    The run it makes again with what live measured
                  </RunPeekLink>
                )}
                {run.calibrated && (
                  <Link to={`/ta/signals/${run.calibrated.rule}#live-check`} className="text-sm font-medium underline-offset-4 hover:underline">
                    Its rule’s live check
                  </Link>
                )}
                {run.forward && (
                  <Link
                    to={`/backtests/experiments/forward/${run.forward.check}`}
                    className="text-sm font-medium underline-offset-4 hover:underline"
                  >
                    Its forward check
                  </Link>
                )}
                {run.made_via?.startsWith('agent:') && (
                  <Link to={`/agent/${encodeURIComponent(run.made_via.slice('agent:'.length))}`}
                    className="text-sm font-medium underline-offset-4 hover:underline">
                    Started by the AI agent
                  </Link>
                )}
                {run.tags.map((tag) => (
                  <Link key={tag} to={`/backtests?tag=${encodeURIComponent(tag)}`} aria-label={`The runs tagged ${tag}`} className="rounded-full">
                    <Badge tone="neutral">{tag}</Badge>
                  </Link>
                ))}
              </div>
              {configuration && (
                <p className="text-sm text-muted-foreground">
                  {run.nightly
                    ? 'A nightly run of the configuration '
                    : 'Of the configuration '}
                  <Link
                    to={configurationHref(configuration.id)}
                    data-page-name=""
                    className="font-medium text-foreground underline-offset-4 hover:underline"
                  >
                    {configuration.name}
                  </Link>
                  {` (${configuration.count} run${configuration.count === 1 ? '' : 's'})`}
                  {run.nightly
                    ? ': the next replaces it once done, unless something rests on it.'
                    : configuration.nightly?.on
                      ? ', made again each evening.'
                      : '.'}
                </p>
              )}
              {run.switched_of && run.switched && (
                <p className="text-sm text-muted-foreground">
                  {twinTitle(run.switched)}, the twin of another run:{' '}
                  <Link to={twinPath(run.switched_of, run.id)} className="font-medium text-foreground underline-offset-4 hover:underline">
                    the two side by side
                  </Link>
                  .
                </p>
              )}
              {(run.sizes_of || otherSizes > 0) && (
                <p className="text-sm text-muted-foreground">
                  {run.sizes_of ? 'One of the bar sizes tried of another run: ' : 'Tried on other bar sizes: '}
                  <Link to={sizesPath(run.id)} className="font-medium text-foreground underline-offset-4 hover:underline">
                    {run.sizes_of ? 'its sizes side by side' : `${otherSizes + 1} sizes side by side`}
                  </Link>
                  .
                </p>
              )}
              <AgentVerdict about={`run:${run.id}`} />
              <RemadeLine run={run} remaking={remaking} asking={remake} />

              {paperLine && (
                <p className="text-sm text-muted-foreground">
                  {paperLine.text}{' '}
                  <Link to={paperLine.link.href} className="font-medium text-foreground underline-offset-4 hover:underline">
                    {paperLine.link.label}
                  </Link>
                </p>
              )}

              <ErrorText error={reference.error} />
              {/* Its progress, then what it left, never cut from one to the other when it ends in front of the reader. */}
              <WorkState
                pending={isActive(run.status.state)}
                done={run.status.state === 'done'}
                doneText="The backtest is done"
                work={
                  <>
                    <Progress run={run} />
                    {setup}
                  </>
                }
              >
                {(run.status.state === 'failed' || run.status.state === 'interrupted') && (
                  <Alert tone="danger" role="alert">
                    <AlertTitle>{run.status.state === 'failed' ? 'The backtest failed' : 'Interrupted'}</AlertTitle>
                    <AlertDescription>
                      <pre className="whitespace-pre-wrap font-mono text-xs">{run.status.error}</pre>
                    </AlertDescription>
                  </Alert>
                )}
                {run.status.state === 'cancelled' && (
                  <Alert tone="neutral">
                    <AlertDescription>Stopped before it was done: nothing of it was kept.</AlertDescription>
                  </Alert>
                )}

                {done && summary && run.kind === 'sweep' && (
                  <>
                    <ScrollProgressNav {...nav} mode="sticky" sections={bar} />
                    <p className="text-sm text-muted-foreground">{daysSentence(summary.days)}</p>
                    <div id="verdict" className={ANCHORED}>
                      <VerdictPanel run={run} />
                    </div>
                    <div id="sweep" className={ANCHORED}>
                      <SweepPanel runId={run.id} fields={fields} stress={Boolean(run.stress_of)} noise={run.noise_of ? (summary.noise ?? []) : undefined} />
                    </div>
                    {!run.stress_of && !run.noise_of && (
                      <div id="choice" className={ANCHORED}>
                        <ChoicePanel runId={run.id} summary={summary} fields={fields} />
                      </div>
                    )}
                  </>
                )}

                {grouped && summary && money ? (
                  // By the room the page has: the AI agent's panel beside it takes half of the window.
                  <Columns layout="main-side" from="xl" by="room" className="@6xl:grid-cols-[minmax(0,1fr)_12rem]">
                    <div className="flex min-w-0 flex-col gap-6">
                      {/* Where there is no room for the list of its parts beside it: its groups alone, in a bar that stays at the top. */}
                      <ScrollProgressNav {...nav} mode="sticky" sections={bar} className="@6xl:hidden" />
                      <RunGroups groups={groups} contents={partsOf(run, summary, money)} />
                    </div>
                    <ScrollProgressNav {...nav} mode="side" sections={outline} className="@max-6xl:hidden" />
                  </Columns>
                ) : (
                  setup
                )}
              </WorkState>
            </div>
          )}
        </QueryState>
      )}

      <Dialog
        open={renaming}
        onClose={() => setRenaming(false)}
        title="Name and tags"
        size="sm"
        footer={
          <>
            <Button variant="ghost" size="sm" onClick={() => setRenaming(false)}>
              Cancel
            </Button>
            <Button size="sm" pending={rename.isPending} disabled={!name.trim()} onClick={() => rename.mutate()}>
              Save
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span className="text-xs text-text-secondary">Name</span>
            <Input value={name} onChange={(event) => setName(event.target.value)} />
          </label>
          <div className="flex flex-col gap-1">
            <span className="text-xs text-text-secondary">Tags</span>
            <TagsField value={tags} onChange={setTags} limits={optionsQuery.data?.limits} />
          </div>
          <ErrorText error={rename.error} />
        </div>
      </Dialog>
    </>
  )
}

/** The groups of a done run's page, each part at its anchor. */
function RunGroups({ groups, contents }: { groups: readonly RunGroup[]; contents: Record<PartId, ReactNode> }) {
  return groups.map((group, place) => (
    <PageGroup key={group.id} id={group.id} title={group.label} quiet={place === 0} className={ANCHORED}>
      {group.parts.map((part) => (
        <div key={part.id} id={part.id} className={cn('min-w-0', ANCHORED)}>
          {contents[part.id]}
        </div>
      ))}
    </PageGroup>
  ))
}

/**
 * Where a run stands against today's code: made again (the run that did, or the
 * one it makes again), being made again, or made with older code and offered to
 * be made again, which the list of runs then follows.
 */
function RemadeLine({
  run,
  remaking,
  asking,
}: {
  run: BacktestRun
  remaking: BacktestRunListed | null
  asking: { mutate: () => void; isPending: boolean; error: Error | null }
}) {
  const link = (id: string, label: string) => (
    <RunPeekLink id={id} className="font-medium text-foreground underline-offset-4 hover:underline">
      {label}
    </RunPeekLink>
  )
  if (run.remade_by) {
    return (
      <p className="text-sm text-muted-foreground">
        Made again on today’s code: {link(run.remade_by, 'the run that made it again')}. What this page shows is what it found on
        its older code.
      </p>
    )
  }
  return (
    <>
      {run.remade_from && (
        <p className="text-sm text-muted-foreground">
          Made again on today’s code from {link(run.remade_from, 'the run before')}, with its settings, script and signals.
        </p>
      )}
      {remaking ? (
        <p className="text-sm text-muted-foreground">
          Being made again on today’s code: {link(remaking.id, `its new run ${STATE_LABEL[remaking.status.state].toLowerCase()}`)}.
        </p>
      ) : (
        remakable(run) && (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
            <span>Made with older code than today’s: what it found may come out otherwise now.</span>
            <Button variant="outline" size="sm" leftIcon={<RotateCcw className="size-3.5" />} pending={asking.isPending} onClick={() => asking.mutate()}>
              Make it again
            </Button>
            <ErrorText error={asking.error} />
          </div>
        )
      )}
    </>
  )
}
