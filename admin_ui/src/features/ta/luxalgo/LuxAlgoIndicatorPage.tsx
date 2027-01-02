// An indicator of LuxAlgo's Library, chart first: the indicator run on a chart of WATA's bars from its whole source
// (nothing taken, nothing saved: IndicatorPreviewChart.tsx), or LuxAlgo's picture of it while its source comes cut;
// then how it works, its Pine source in colour, whether it can become a signal rule as it is (its rule check, its
// source's part read here, its run test on recorded bars asked of the server) and what WATA knows of it, beside the
// facts at a glance; and its taking as one of the operator's scripts, whole, its origin kept.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Tabs,
  Badge,
  Button,
  CopyButton,
  DescriptionList,
  FormControl,
  FormDescription,
  FormItem,
  FormLabel,
  formatDay,
  Hint,
  Input,
  PageHeader,
  Panel,
  QueryState,
  Select,
  Dialog,
  useDescribeError,
  FilterBar,
  Columns,
  TabPanel,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { RouterLink } from 'ioiti-ui/react-router'
import { ExternalLink, FileDown } from 'lucide-react'
import { lazy, Suspense, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict } from '@/features/agent/AgentVerdict'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { PREVIEW_TIMEFRAME, PREVIEW_TIMEFRAMES, previewAssets, previewSymbol } from '@/features/ta/chart/previewModel'
import { ruleDiagnostics } from '@/features/ta/editor/diagnostics'
import { triedRuleCheck } from '@/features/ta/engine/ruleCheck'
import type { RuleCheck } from '@/features/ta/engine/ruleCheck'
import { RuleCheckPanel } from '@/features/ta/ruleCheck/RuleCheckPanel'
import { draftReport, testingOf, VERDICT_LABEL } from '@/features/ta/ruleCheck/ruleCheckModel'
import { useAskRuleTest, useLuxalgoRuleCheck } from '@/features/ta/ruleCheck/useRuleCheck'
import { lineOf } from '@/features/ta/script/scriptPageModel'
import { api, isNotFound } from '@/lib/api'
import type { LuxAlgoCompat, LuxAlgoFamily, LuxAlgoIndicator, LuxAlgoSource, RuleCheckSummary, RuleFinding } from '@/lib/types'

import { InWataPanel } from './InWataPanel'
import { LuxAlgoPicture } from './LuxAlgoPicture'
import { LuxAlgoWriteUp } from './LuxAlgoWriteUp'
import {
  canTake,
  COMPAT_LABEL,
  COMPAT_TONE,
  conceptPath,
  licenceTerms,
  LUXALGO_PATH,
  sourceLinesSaid,
  sourceSaid,
} from './luxalgoModel'
import { familyName, useIndicatorCheck, useLuxAlgoFamilies, useLuxAlgoStatus } from './useLuxAlgo'

// Vela and CodeMirror only once their parts of the page are shown.
const IndicatorPreviewChart = lazy(() =>
  import('@/features/ta/chart/IndicatorPreviewChart').then((module) => ({ default: module.IndicatorPreviewChart })),
)
const PineEditor = lazy(() => import('@/features/ta/editor/PineEditor').then((module) => ({ default: module.PineEditor })))

const OUT = 'inline-flex items-center gap-1 text-sm text-foreground underline underline-offset-4'
const TABS = [
  { id: 'about', label: 'How it works' },
  { id: 'source', label: 'Pine source' },
  { id: 'rule', label: 'As a signal rule' },
  { id: 'wata', label: 'In WATA' },
] as const
type Tab = (typeof TABS)[number]['id']
const tabOf = (value: string | null): Tab => (value === 'source' || value === 'rule' || value === 'wata' ? value : 'about')
const nothing = () => undefined

function TakeDialog({ indicator, source, onClose }: { indicator: LuxAlgoIndicator; source: LuxAlgoSource; onClose: () => void }) {
  const navigate = useNavigate()
  const describe = useDescribeError()
  const [name, setName] = useState(indicator.name)
  const terms = licenceTerms(source.licence)
  const take = useAction({
    mutationFn: () => api.takeLuxalgoIndicator(indicator.slug, name.trim()),
    invalidates: [['ta-scripts'], ['luxalgo', 'indicator', indicator.slug]],
    success: (made) => ({ title: 'Taken as your script', description: `${made.name}, version ${made.version}`, tone: 'neutral' }),
    failure: 'inline',
    onSuccess: (made) => void navigate(`/ta/indicators/${made.id}`),
  })
  return (
    <Dialog
      open
      onClose={onClose}
      title={`Take ${indicator.name} as your script`}
      description="Its whole source becomes one of your scripts, its header kept: test it, map its alerts and change it as any other."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!name.trim()} pending={take.isPending} onClick={() => take.mutate()}>
            Take it
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <FormItem>
          <FormLabel htmlFor="luxalgo-name">Name of your script</FormLabel>
          <FormControl>
            <Input id="luxalgo-name" maxLength={80} value={name} onChange={(event) => setName(event.target.value)} />
          </FormControl>
          <FormDescription>A name of yours not taken yet.</FormDescription>
        </FormItem>
        <Alert tone="neutral">
          <AlertDescription>
            LuxAlgo publishes it under {source.licence ?? 'its own licence'}
            {terms ? `: ${terms}` : ''}. Its terms are yours to check before trading it; its page on LuxAlgo&apos;s site says them.
          </AlertDescription>
        </Alert>
        {take.isError && (
          <Alert tone="danger" role="alert">
            <AlertDescription>{describe(take.error)}</AlertDescription>
          </Alert>
        )}
      </div>
    </Dialog>
  )
}

/** The indicator on a chart of WATA's bars, run from its whole source; LuxAlgo's picture of it otherwise. */
function OnAChart({ indicator, source, signedIn }: {
  indicator: LuxAlgoIndicator
  source: { data?: LuxAlgoSource; isPending: boolean; error: Error | null }
  signedIn: boolean
}) {
  const { timezone } = useSession()
  const assetsQuery = useQuery({ queryKey: ['data-assets', 'all'], queryFn: () => api.dataAssets('all'), staleTime: 60_000 })
  const [chosen, setChosen] = useState<string | null>(null)
  const [timeframe, setTimeframe] = useState(PREVIEW_TIMEFRAME)
  const listed = assetsQuery.data?.items ?? []
  const assets = previewAssets(listed)
  const symbol = previewSymbol(listed, chosen)
  const whole = canTake(source.data)
  const picture = (
    <LuxAlgoPicture
      url={indicator.image_url}
      name={indicator.name}
      family={indicator.family}
      className="mx-auto max-w-3xl rounded-xl border border-border"
    />
  )
  return (
    <Panel
      bar
      title="On a chart"
      description={whole
        ? "Run by WATA from LuxAlgo's source on WATA's own bars, with its own inputs: nothing taken, nothing saved."
        : undefined}
    >
      <QueryState isPending={source.isPending} error={null} hasData>
        {whole && source.data?.source ? (
          <div className="space-y-3">
            {assets.length > 0 && (
              <FilterBar align="end">
                <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs sm:w-56 sm:flex-none">
                  <span className="text-text-secondary">Asset</span>
                  <Select value={symbol} onChange={(event) => setChosen(event.target.value)}
                    options={assets.map((asset) => ({ value: asset.symbol, label: asset.label }))} />
                </label>
                <label className="flex w-32 flex-col gap-1 text-xs sm:w-36">
                  <span className="text-text-secondary">Bars</span>
                  <Select value={timeframe} onChange={(event) => setTimeframe(event.target.value)} options={PREVIEW_TIMEFRAMES} />
                </label>
              </FilterBar>
            )}
            {/* Built once the assets are known: the asset it opens on is the Charts page's. */}
            {!assetsQuery.isPending && (
              <Suspense fallback={<div className="h-72 rounded-xl border border-border sm:h-[28rem]" />}>
                <IndicatorPreviewChart source={source.data.source} name={indicator.name} symbol={symbol} timeframe={timeframe}
                  timeZone={timezone} />
              </Suspense>
            )}
          </div>
        ) : (
          <div className="space-y-3">
            {picture}
            <p className="text-center text-sm text-text-secondary">
              LuxAlgo&apos;s picture of it.{' '}
              {source.error
                ? `Its source could not be read: ${source.error.message}`
                : !source.data?.available || !source.data.source
                  ? 'LuxAlgo publishes no source of it to run.'
                  : signedIn
                    ? 'LuxAlgo gives only a part of its source: it runs whole or not at all.'
                    : (
                      <>
                        Sign in to LuxAlgo to run it on WATA&apos;s bars:{' '}
                        <Link to={LUXALGO_PATH} className="underline underline-offset-4">on the LuxAlgo Library page</Link>.
                      </>
                    )}
            </p>
          </div>
        )}
      </QueryState>
    </Panel>
  )
}

/** Its Pine source, coloured as the editor colours it, read only: what keeps it from being a signal rule marked at its lines. */
function SourceTab({ indicator, source, signedIn, check, line }: {
  indicator: LuxAlgoIndicator
  source: LuxAlgoSource | undefined
  signedIn: boolean
  /** What its whole source says as a rule, marked at its lines. */
  check: RuleCheck | null
  /** The line a finding of its rule check leads to. */
  line: number | null
}) {
  const cut = source ? sourceSaid(source) : null
  const marks = useMemo(() => (check ? ruleDiagnostics(check) : []), [check])
  return (
    <div className="space-y-3">
      {source?.licence && (
        <p className="text-sm text-text-secondary">
          Under {source.licence}{source.owner ? `, © ${source.owner}` : ''}, as its header says.
        </p>
      )}
      {cut && (
        <Alert tone="neutral">
          <AlertDescription>
            {cut}{' '}
            {source?.available && !signedIn && (
              <Link to={LUXALGO_PATH} className="underline underline-offset-4">
                Sign in on the LuxAlgo Library page
              </Link>
            )}
          </AlertDescription>
        </Alert>
      )}
      {source?.source && (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm font-medium">
              {source.complete ? `${indicator.name}, whole` : `${indicator.name}, its first lines`}
            </span>
            <CopyButton value={source.source} label="Copy the code" showLabel size="sm" />
          </div>
          <Suspense fallback={<div className="h-[24rem] rounded-xl border border-border sm:h-[32rem]" />}>
            <PineEditor value={source.source} onChange={nothing} diagnostics={marks} label={`Pine source of ${indicator.name}`}
              readOnly reveal={line} className="h-[24rem] sm:h-[32rem]" />
          </Suspense>
        </>
      )}
    </div>
  )
}

/**
 * Whether it can become a signal rule as it is: what its whole source says, read here at once, and its run test on
 * recorded bars, asked of the server. Its alerts are added once it is taken as the operator's script, in its editor.
 */
function RuleTab({ slug, source, check, lineHref }: {
  slug: string
  source: LuxAlgoSource | undefined
  /** What its whole source says, read here: shown until the server's report comes. */
  check: RuleCheck | null
  lineHref: (finding: RuleFinding) => string | null
}) {
  const whole = !!source?.source && !!source.complete
  const served = useLuxalgoRuleCheck(slug, whole)
  const ask = useAskRuleTest((body) => api.testLuxalgoAsRule(slug, body))
  if (!source) return <p className="text-sm text-muted-foreground">Its source is being read.</p>
  if (!whole) {
    return (
      <Alert tone="neutral">
        <AlertDescription>Its rule check reads its whole source: {sourceSaid(source) ?? 'LuxAlgo gives a part of it'}</AlertDescription>
      </Alert>
    )
  }
  const report = served.data?.report ?? (check ? draftReport(check) : null)
  const state = served.data?.state
  if (!report) return <p className="text-sm text-muted-foreground">{served.isPending ? 'Its rule check is being read.' : 'Its rule check could not be made.'}</p>
  return (
    <RuleCheckPanel
      report={report}
      testing={testingOf(state, { luxalgo: slug })}
      onTest={() => ask.mutate({ bars: '1' })}
      testLabel="Test on recorded bars (1 min)"
      testRefusal={state && !state.available ? 'The run test is a Pine study, which this admin does not run' : null}
      testPending={ask.isPending}
      lineHref={lineHref}
      aside={report.candidates.length > 0 ? (
        <p className="text-sm text-muted-foreground">Take it as your script to add these alerts: its editor writes them in, unsaved.</p>
      ) : null}
    />
  )
}

/** What there is to know of it at a glance, and where it lives outside WATA. */
function AtAGlance({ indicator, source, compat, asRule, families, picture }: {
  indicator: LuxAlgoIndicator
  source: LuxAlgoSource | undefined
  compat: LuxAlgoCompat | null
  /** Whether it can become a signal rule: its newest report, else what its whole source says. */
  asRule: Pick<RuleCheckSummary, 'verdict'> | null
  families?: LuxAlgoFamily[]
  /** Its picture, unless the chart's panel shows it already. */
  picture: boolean
}) {
  const terms = licenceTerms(source?.licence)
  return (
    <Panel title="At a glance">
      <div className="space-y-4">
        {picture && (
          <LuxAlgoPicture url={indicator.image_url} name={indicator.name} family={indicator.family}
            className="rounded-lg border border-border" />
        )}
        <DescriptionList
          items={[
            { term: 'Family', details: familyName(families, indicator.family) },
            ...(indicator.date_displayed ? [{ term: 'Published', details: formatDay(indicator.date_displayed) }] : []),
            { term: 'By', details: indicator.author ?? 'LuxAlgo' },
            { term: 'Licence', details: source?.licence ? `${source.licence}${source.owner ? `, © ${source.owner}` : ''}` : 'Not read yet' },
            { term: 'Source', details: sourceLinesSaid(source) },
            { term: 'On WATA', details: compat ? COMPAT_LABEL[compat.state] : 'Not checked yet' },
            { term: 'As a rule', details: asRule ? VERDICT_LABEL[asRule.verdict] : 'Not checked yet' },
          ]}
        />
        {terms && <p className="text-sm text-muted-foreground">Its licence: {terms}. Its terms are yours to check before trading it.</p>}
        {!!indicator.concepts?.length && (
          <div className="flex flex-wrap gap-2">
            {indicator.concepts.map((concept) => (
              <Link key={concept.slug} to={conceptPath(concept.slug)} data-page-name="">
                <Badge variant="outline">{concept.name}</Badge>
              </Link>
            ))}
          </div>
        )}
        <div className="flex flex-col gap-2">
          {source?.chart_url && (
            <a href={source.chart_url} target="_blank" rel="noopener noreferrer" className={OUT}>
              Open on Vela <ExternalLink className="size-3.5" aria-hidden />
            </a>
          )}
          {indicator.url && (
            <a href={indicator.url} target="_blank" rel="noopener noreferrer" className={OUT}>
              On LuxAlgo&apos;s site <ExternalLink className="size-3.5" aria-hidden />
            </a>
          )}
        </div>
      </div>
    </Panel>
  )
}

export function LuxAlgoIndicatorPage() {
  const { slug = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const tab = tabOf(params.get('tab'))
  const status = useLuxAlgoStatus()
  const enabled = !!status.data?.enabled
  const signedIn = !!status.data?.signed_in
  const families = useLuxAlgoFamilies(enabled)
  const indicator = useQuery({ queryKey: ['luxalgo', 'indicator', slug], queryFn: () => api.luxalgoIndicator(slug), enabled })
  const queryClient = useQueryClient()
  const source = useQuery({
    // Read again once signed in: signed out, it was cut.
    queryKey: ['luxalgo', 'source', slug, signedIn],
    queryFn: async () => {
      const found = await api.luxalgoSource(slug)
      // A source read whole is queued for its check: the checks are read again, and followed while it waits.
      if (found.complete) void queryClient.invalidateQueries({ queryKey: ['luxalgo', 'compat'] })
      return found
    },
    enabled: enabled && !!indicator.data,
  })
  const compat = useIndicatorCheck(slug, indicator.data?.known?.compat)
  const [taking, setTaking] = useState(false)
  // What its whole source says as a rule, read once: a source runs to a thousand lines.
  const sourceCheck = useMemo(
    () => (source.data?.source && source.data.complete ? triedRuleCheck(source.data.source) : null),
    [source.data],
  )

  if (isNotFound(indicator.error)) {
    return (
      <NotFoundState
        title="No such indicator"
        description="LuxAlgo's Library has no indicator at this address."
        suggestions={[{ label: 'LuxAlgo Library', href: LUXALGO_PATH, description: "LuxAlgo's indicators and concepts" }]}
      />
    )
  }
  const found = indicator.data
  const cut = source.data ? sourceSaid(source.data) : null
  const takeable = canTake(source.data)
  const takeButton = (
    <Button leftIcon={<FileDown className="size-4" aria-hidden />} disabled={!takeable} onClick={() => setTaking(true)}>
      Take as my script
    </Button>
  )
  // A tab's address keeps the rest of the page's (the AI agent's sheet).
  const tabHref = (id: Tab) => {
    const next = new URLSearchParams(params)
    next.set('tab', id)
    return `?${next.toString()}`
  }
  const tabs = TABS.map((entry) => ({ ...entry, href: tabHref(entry.id) }))
  // A finding of its rule check leads to its line in the source.
  const sourceLineHref = (finding: RuleFinding) => {
    const place = finding.places[0]
    if (!place || place.file !== null) return null
    const next = new URLSearchParams(params)
    next.set('tab', 'source')
    next.set('line', String(place.line))
    return `?${next.toString()}`
  }
  const asRule = found?.known?.rule_check ?? sourceCheck
  const loading = status.isPending || (enabled && indicator.isPending)
  return (
    <>
      <PageHeader
        // Until it is read, the name its link said.
        title={found?.name ?? (loading ? undefined : 'Indicator')}
        description={found
          ? [familyName(families.data?.families, found.family), found.date_displayed && formatDay(found.date_displayed), `by ${found.author ?? 'LuxAlgo'}`]
            .filter(Boolean).join(' · ')
          : undefined}
        actions={found && (
          <>
            <AskAgentLink subject={{ kind: 'luxalgo', id: slug }} label="Ask the AI agent about it" />
            {takeable ? takeButton : <Hint content={cut ?? 'Its source is being read'} wrap>{takeButton}</Hint>}
          </>
        )}
      />
      {found && (
        <div className="flex flex-wrap items-center gap-2">
          {source.data?.licence && <Badge variant="outline">{source.data.licence}</Badge>}
          <Badge tone={compat ? COMPAT_TONE[compat.state] : 'neutral'} dot>
            {compat ? COMPAT_LABEL[compat.state] : 'Not checked on WATA'}
          </Badge>
          {!!found.known?.scripts.length && <Badge tone="neutral">Taken</Badge>}
        </div>
      )}
      {found && <AgentVerdict about={`luxalgo:${slug}`} />}
      <QueryState isPending={loading} error={status.error ?? indicator.error} hasData={!!found || !enabled}>
        {!enabled && (
          <Alert tone="neutral">
            <AlertDescription>
              LuxAlgo&apos;s tools are switched off (<code>admin.luxalgo_enabled</code>).
            </AlertDescription>
          </Alert>
        )}
        {found && (
          <div className="space-y-6">
            <OnAChart indicator={found} source={source} signedIn={signedIn} />
            <Columns layout="thirds">
              <div className="min-w-0 space-y-4 lg:col-span-2">
                <Tabs
                  tabs={tabs}
                  value={tab}
                  onChange={(next) => setParams((before) => {
                    const after = new URLSearchParams(before)
                    after.set('tab', next)
                    return after
                  })}
                  linkComponent={RouterLink}
                  renderContent={false}
                />
                <TabPanel tabs={tabs} value={tab}>
                  {tab === 'about' && (
                    found.body_markdown ? (
                      <Panel>
                        <LuxAlgoWriteUp markdown={found.body_markdown} />
                      </Panel>
                    ) : (
                      <p className="text-sm text-muted-foreground">LuxAlgo says nothing more of it.</p>
                    )
                  )}
                  {tab === 'source' && (
                    <Panel>
                      <QueryState query={source}>
                        {(read) => (
                          <SourceTab indicator={found} source={read} signedIn={signedIn} check={sourceCheck} line={lineOf(params.get('line'))} />
                        )}
                      </QueryState>
                    </Panel>
                  )}
                  {tab === 'rule' && <RuleTab slug={slug} source={source.data} check={sourceCheck} lineHref={sourceLineHref} />}
                  {tab === 'wata' && found.known && <InWataPanel slug={slug} known={found.known} />}
                </TabPanel>
              </div>
              <AtAGlance indicator={found} source={source.data} compat={compat} asRule={asRule} families={families.data?.families}
                picture={takeable} />
            </Columns>
          </div>
        )}
      </QueryState>
      {taking && found && source.data && <TakeDialog indicator={found} source={source.data} onClose={() => setTaking(false)} />}
      {found && <AgentSheet subject={{ kind: 'luxalgo', id: slug, label: `LuxAlgo's ${found.name}` }} />}
    </>
  )
}
