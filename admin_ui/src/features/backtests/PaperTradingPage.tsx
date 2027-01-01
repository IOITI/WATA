import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription, Badge, ButtonLink, landOn, PageHeader, Panel, QueryState, Section, TextLink } from 'ioiti-ui'
import { useEffect } from 'react'
import { Navigate, useLocation, useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { ClaudeBadge } from '@/components/status'
import { useSession } from '@/features/auth/auth-context'
import { useEdgeWatch } from '@/features/edgeWatch/useEdgeWatch'
import { LivePaperPanel } from '@/features/performance/LivePaperPanel'
import { madeByClaude } from '@/features/system/claude'
import { barsLabel, MODE_LABEL, MODE_TONE } from '@/features/ta/signals/ruleModel'
import { RulePeekName } from '@/features/ta/signals/RulePeek'
import { api } from '@/lib/api'

import { PaperDays, PaperHolds, PaperReport, Reference } from './PaperParts'
import { LIVE_OWNER, paperRules, paperSectionId, paperTradingHref, reportState } from './paperModel'
import { BacktestsDisabled } from './parts'
import { usePaper } from './usePaper'

/**
 * Paper trading, in the Backtests section: each rule in shadow and the signals WATA received, traded each finished
 * day by a run of their own: whether they still look like their reference (Edge Watch), their report, one run of every
 * day since they began, as any backtest is read, and their days.
 */
export function PaperTradingPage() {
  const { backtests_enabled: enabled } = useSession()
  const paperQuery = usePaper(enabled)
  const rulesQuery = useQuery({ queryKey: ['ta-rules'], queryFn: api.taRules, enabled })
  const paper = paperQuery.data
  const rules = rulesQuery.data?.rules
  const shown = rules ? paperRules(rules, paper) : []
  // Said beside what is on paper, which waits for none of it.
  const edges = useEdgeWatch(enabled).data

  // An address that names a rule's place (#rule-…, #live) is brought to it once they are drawn, however long that took:
  // the shell does it too, but waits for it a few seconds only.
  const { hash } = useLocation()
  const drawn = Boolean(paper && rules)
  useEffect(() => {
    if (drawn && hash) landOn(document.getElementById(decodeURIComponent(hash.slice(1))), { block: 'start' })
  }, [drawn, hash])

  return (
    <>
      <PageHeader
        title="Paper trading"
        description="Each evening, the day’s signals are traded without money, as WATA would have traded them. Nothing here trades."
      />
      {!enabled ? (
        <BacktestsDisabled />
      ) : (
        <QueryState queries={[paperQuery, rulesQuery]}>
          <div className="flex flex-col gap-6">
            {shown.length === 0 && (
              <Alert tone="neutral">
                <AlertDescription>
                  No rule is in shadow: paper trading starts the night after one is put in shadow on the{' '}
                  <TextLink href="/ta/signals">Signal rules</TextLink> page.
                </AlertDescription>
              </Alert>
            )}
            {shown.map(({ rule, entry }) => (
              <Panel
                key={rule.id}
                id={paperSectionId(rule.id)}
                title={
                  <span className="flex flex-wrap items-center gap-2">
                    <RulePeekName id={rule.id} name={rule.name} />
                    <Badge tone={MODE_TONE[rule.mode]}>{MODE_LABEL[rule.mode]}</Badge>
                    {madeByClaude(rule) && <ClaudeBadge />}
                  </span>
                }
                description={`${rule.indice} · ${rule.asset.key}, ${barsLabel(rule.bars)}`}
              >
                <div className="mb-5 space-y-1">
                  <PaperHolds edge={edges?.rules[rule.id]} whyHref={`/ta/signals/${rule.id}#edge-watch`} />
                  <Reference reference={entry?.reference ?? null} ruleId={rule.id} />
                </div>
                <PaperReport owner={rule.id} entry={entry} inShadow={rule.mode !== 'off'} canAsk={rule.mode !== 'off'} />
                <Section title="Its days on paper" description="Each from an account of its own, where the report carries one account from day to day.">
                  <PaperDays days={entry?.days ?? []} madeAgain={rule.mode !== 'off'} />
                </Section>
              </Panel>
            ))}
            <Panel
              id={paperSectionId(LIVE_OWNER)}
              title="The signals WATA received"
              description="From TradingView or from a live rule, traded on paper under the live settings."
            >
              <div className="mb-5 empty:hidden">
                <PaperHolds edge={edges?.live ?? undefined} whyHref="/performance#edge-watch" />
              </div>
              <PaperReport
                owner={LIVE_OWNER}
                entry={paper?.live ?? undefined}
                inShadow
                canAsk={Boolean(paper?.live && (paper.live.days.length > 0 || paper.live.report))}
              />
            </Panel>
            <LivePaperPanel enabled={enabled} />
          </div>
        </QueryState>
      )}
    </>
  )
}

/** The newest report of a rule (or of the signals received), whatever its run is tonight: a bookmark keeps working. */
export function PaperReportPage() {
  const { owner = '' } = useParams()
  const { backtests_enabled: enabled } = useSession()
  const paperQuery = usePaper(enabled)
  const rulesQuery = useQuery({ queryKey: ['ta-rules'], queryFn: api.taRules, enabled })
  const entry = owner === LIVE_OWNER ? paperQuery.data?.live : paperQuery.data?.rules[owner]
  const rule = rulesQuery.data?.rules.find((item) => item.id === owner)
  const report = entry?.report

  if (report) return <Navigate to={`/backtests/${report.run_id}`} replace />
  if (paperQuery.data && rulesQuery.data && owner !== LIVE_OWNER && !rule && !entry) {
    return (
      <NotFoundState
        title="No such rule on paper"
        description="No signal rule has this address: it may have been deleted, or the address is mistyped."
        suggestions={[
          { label: 'Paper trading', href: '/backtests/paper', description: 'Every rule traded on paper' },
          { label: 'Signal rules', href: '/ta/signals', description: 'The rules the TA engine runs' },
        ]}
      />
    )
  }
  const name = owner === LIVE_OWNER ? 'the signals WATA received' : (rule?.name ?? 'this rule')
  return (
    <>
      {/* Paper trading is its entry of the menu: the trail names it, the page does not again. */}
      <PageHeader title="Paper report" description={`The report of ${name} since it began.`} />
      {!enabled ? (
        <BacktestsDisabled />
      ) : (
        <QueryState isPending={paperQuery.isPending || rulesQuery.isPending} error={paperQuery.error ?? rulesQuery.error} hasData={Boolean(paperQuery.data)}>
          <Panel>
            <div className="space-y-3 text-sm">
              <p>{reportState(entry ?? undefined, owner === LIVE_OWNER || rule?.mode === 'shadow').text}</p>
              <ButtonLink href={paperTradingHref(owner)} variant="outline" size="sm">
                Back to paper trading
              </ButtonLink>
            </div>
          </Panel>
        </QueryState>
      )}
    </>
  )
}
