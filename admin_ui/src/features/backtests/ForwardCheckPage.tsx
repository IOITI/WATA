import { useQuery } from '@tanstack/react-query'
import {
  AdvancedDataTable,
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  ConfirmAction,
  formatDateTime,
  formatDay,
  formatNumber,
  formatPercent,
  PageHeader,
  Panel,
  QueryState,
  TextLink,
} from 'ioiti-ui'
import type { ColumnDef } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { useSession } from '@/features/auth/auth-context'
import { TrackCone, TrackFigures } from '@/features/edgeWatch/EdgeWatchPanel'
import { againstSentences, memberNames, sharePercent } from '@/features/portfolios/portfolios'
import { api, isNotFound } from '@/lib/api'
import type { ForwardCheckLine, ForwardCheckWhole, PortfolioJudgement } from '@/lib/types'

import { CandidateLink } from './CandidateLink'
import { configurationHref } from './configurations'
import { CHALLENGER_SAID, challengerSentence, ENDED_SAID, FORWARD_CHECK_NOT_FOUND, forwardLabel, forwardTone, reasonsSaid } from './experiments'

function historyColumns(timezone: string, ofPortfolio: boolean): ColumnDef<ForwardCheckLine>[] {
  return [
    { id: 'at', header: 'Judged', accessorKey: 'at', sortable: true, cell: ({ row }) => formatDateTime(row.at, timezone, false) },
    { id: 'to', header: 'Up to', accessorFn: (row) => row.to ?? '', cell: ({ row }) => (row.to ? formatDay(row.to) : '—') },
    { id: 'days', header: 'Days', accessorKey: 'days_tested', cell: ({ row }) => <span className="tabular-nums">{row.days_tested}</span> },
    { id: 'n', header: 'Trades', accessorKey: 'n', cell: ({ row }) => <span className="tabular-nums">{formatNumber(row.n)}</span> },
    {
      id: 'result',
      header: 'Result',
      accessorKey: 'cumulative',
      cell: ({ row }) => <span className="tabular-nums">{formatPercent(row.cumulative, true)}</span>,
    },
    { id: 'verdict', header: 'Verdict', accessorKey: 'verdict', cell: ({ row }) => <Badge tone={forwardTone(row.verdict)}>{forwardLabel(row.verdict)}</Badge> },
    // A portfolio's members have a run each, named beside them.
    ...(ofPortfolio ? [] : [{
      id: 'run',
      header: 'Its run',
      accessorKey: 'run',
      cell: ({ row }) => row.run && <CandidateLink id={row.run} className="text-xs underline-offset-2 hover:underline" />,
    } satisfies ColumnDef<ForwardCheckLine>]),
  ]
}

/** A portfolio on its later days, beside the member that had done best alone when it was concluded. */
function PortfolioLater({ judged, of }: { judged: PortfolioJudgement; of: NonNullable<ForwardCheckWhole['portfolio']> }) {
  const best = memberNames(of.members)(of.best)
  return (
    <ul className="flex flex-col gap-1.5 text-sm">
      {againstSentences(judged.against_best, best).map((sentence) => <li key={sentence}>{sentence}</li>)}
      <li>
        Its worst fall is {formatPercent(judged.portfolio.worst_drawdown, true)}, against {formatPercent(judged.alone.worst_drawdown, true)} for {best} alone.
      </li>
    </ul>
  )
}

/**
 * A kept conclusion judged on the days after it: its candidate asked again each evening on the days no run of its
 * family had seen, its trades set against Edge Watch's model of the candidate (src/admin/forward_checks.py).
 */
export function ForwardCheckPage() {
  const { checkId = '' } = useParams()
  const { timezone } = useSession()
  const [stopping, setStopping] = useState(false)
  const checkQuery = useQuery({ queryKey: ['forward-check', checkId], queryFn: () => api.forwardCheck(checkId), refetchInterval: 60_000 })
  const check = checkQuery.data
  const stop = useAction({
    mutationFn: () => api.stopForwardCheck(checkId),
    invalidates: [['forward-check', checkId], ['forward-checks'], ['experiments']],
    failure: 'inline',
    onSuccess: () => setStopping(false),
  })

  if (isNotFound(checkQuery.error)) return <NotFoundState {...FORWARD_CHECK_NOT_FOUND} />

  const judged = check?.judgement ?? null
  const track = judged && 'reasons' in judged ? { ...judged, path: check?.path ?? [] } : null
  return (
    <>
      <PageHeader
        title={check ? `Forward check: ${check.title ?? check.experiment}` : checkQuery.isLoading ? undefined : 'Forward check'}
        description={check ? `${check.family ?? ''} · judged from ${formatDay(check.start)} on the days no run of its family had seen` : undefined}
        actions={
          check?.state === 'active' && (
            <Button variant="secondary" size="sm" onClick={() => setStopping(true)}>
              Stop it
            </Button>
          )
        }
      />
      <QueryState query={checkQuery}>
        {(check) => (
          <div className="flex flex-col gap-6">
            <Panel bar expandable={Boolean(track && check.cone)} title="On later days">
              <div className="flex flex-col gap-4">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={forwardTone(judged?.verdict ?? null)}>{forwardLabel(judged?.verdict ?? null)}</Badge>
                  {check.state === 'ended' ? (
                    <Badge tone="neutral">Ended{check.why ? `: ${ENDED_SAID[check.why]}` : ''}</Badge>
                  ) : (
                    <Badge tone="success" dot>
                      Judged each evening
                    </Badge>
                  )}
                </div>
                {track && track.reasons.length > 0 && <p className="text-sm">{reasonsSaid(track.reasons)}</p>}
                {judged && 'against_best' in judged && check.portfolio && <PortfolioLater judged={judged} of={check.portfolio} />}
                {!judged && (
                  <p className="text-sm text-muted-foreground">
                    Its first run is asked once the market is closed, after the day&apos;s nightly runs, while nothing else waits.
                    The days of the lock box are not judged.
                  </p>
                )}
                {check.last?.error && (
                  <Alert tone="warning">
                    <AlertTitle>Its last run was not asked</AlertTitle>
                    <AlertDescription>{check.last.error}</AlertDescription>
                  </Alert>
                )}
                {track && check.model?.usable && <TrackFigures track={track} />}
                {track && <TrackCone cone={check.cone} track={track} label="Its trades on later days" />}
              </div>
            </Panel>
            {check.against_live && (
              <Panel
                title="Against the live configuration"
                description="Its days set against the live configuration traded on paper on the same days: whether it would do better than what WATA trades now."
              >
                <div className="flex flex-col gap-2 text-sm">
                  <div>
                    <Badge tone={CHALLENGER_SAID[check.against_live.verdict].tone}>{CHALLENGER_SAID[check.against_live.verdict].label}</Badge>
                  </div>
                  <p>{challengerSentence(check.against_live)}</p>
                </div>
              </Panel>
            )}
            <Panel title="What it judges">
              <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
                <div>
                  <dt className="text-xs text-muted-foreground">Candidate</dt>
                  <dd>
                    <CandidateLink id={check.candidate} />
                    {check.candidate !== check.first_candidate && (
                      <span className="text-xs text-muted-foreground"> (made again from {check.first_candidate})</span>
                    )}
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">Experiment</dt>
                  <dd>
                    <Link to="/backtests/experiments" className="underline-offset-2 hover:underline">
                      {check.title ?? check.experiment}
                    </Link>
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">Started</dt>
                  <dd>
                    {formatDateTime(check.started_at, timezone, false)}
                    {check.by && <span className="text-xs text-muted-foreground"> by {check.by}</span>}
                  </dd>
                </div>
                {check.portfolio ? (
                  <div className="sm:col-span-2">
                    <dt className="text-xs text-muted-foreground">Its members, as it was concluded</dt>
                    <dd>
                      <ul className="flex flex-col gap-1">
                        {check.portfolio.members.map((member) => (
                          <li key={member.configuration} className="flex flex-wrap items-baseline gap-x-2">
                            <span>{sharePercent(member.share)} <TextLink href={configurationHref(member.configuration)}>{member.name}</TextLink></span>
                            {member.run && <span className="text-xs text-muted-foreground">its newest run, <CandidateLink id={member.run} /></span>}
                            {member.last?.error && <span className="text-xs text-muted-foreground">not asked: {member.last.error}</span>}
                          </li>
                        ))}
                      </ul>
                    </dd>
                  </div>
                ) : (
                  <div>
                    <dt className="text-xs text-muted-foreground">Its model</dt>
                    <dd>
                      {check.model?.reference
                        ? `${check.model.reference.trades} trades over ${check.model.reference.days} days, ${formatPercent(check.model.reference.mean, true)} a trade`
                        : '—'}
                    </dd>
                  </div>
                )}
              </dl>
            </Panel>
            <AdvancedDataTable<ForwardCheckLine>
              title="Each evening"
              emptyTitle="Not judged yet"
              data={check.history}
              columns={historyColumns(timezone, !!check.portfolio)}
              getRowId={(row) => `${row.run ?? row.to}-${row.at}`}
              defaultPageSize={10}
              selectable={false}
            />
          </div>
        )}
      </QueryState>
      <ConfirmAction
        open={stopping}
        title="Stop this forward check"
        description="Its runs are no longer asked: what it judged stays, written in the journal, and its place is freed for another."
        warning="Nothing that trades changes."
        gesture="button"
        confirmLabel="Stop it"
        pending={stop.isPending}
        error={stop.error}
        onConfirm={() => stop.mutate()}
        onClose={() => setStopping(false)}
      />
    </>
  )
}
