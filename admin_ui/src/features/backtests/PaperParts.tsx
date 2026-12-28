// A rule's paper trading, as Backtests › Paper trading and a rule's own page draw it (SignalRulePage.tsx): its report
// since it began, the run of reference its days are set against, and its days on paper one by one.

import { useQueryClient } from '@tanstack/react-query'
import {
  Button,
  ButtonLink,
  ErrorText,
  Fold,
  formatDateTime,
  formatDay,
  formatNumber,
  formatPercent,
  Hint,
  KpiGrid,
  KpiTile,
  Section,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { FileText, RotateCcw } from 'lucide-react'
import { Link } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import type { BacktestPaperDay, BacktestPaperEntry, BacktestPaperReference } from '@/lib/types'

import { STATE_LABEL } from './model'
import { paperReportHref, reportPeriod, reportState, versionsSentence } from './paperModel'
import { OlderCodeBadge } from './parts'

/** An owner's report since it began: its figures, where it stands, and the way to it. */
export function PaperReport({
  owner,
  entry,
  inShadow,
  canAsk,
}: {
  owner: string
  entry: BacktestPaperEntry | undefined
  inShadow: boolean
  canAsk: boolean
}) {
  const { timezone } = useSession()
  const queryClient = useQueryClient()
  const ask = useAction({
    mutationFn: () => api.askPaperReport(owner),
    invalidates: [['live-paper']],
    failure: 'inline',
    onSuccess: (paper) => {
      queryClient.setQueryData(['backtest-paper'], paper)
    },
  })
  const report = entry?.report ?? null
  const state = reportState(entry, inShadow)
  const headline = report?.headline ?? null
  const versions = versionsSentence(report?.versions)
  return (
    <Section
      title={report ? `Report, ${reportPeriod(report)}` : 'Report'}
      description={
        <span className={state.tone === 'warning' ? 'text-warning' : undefined}>
          {state.text}
          {report?.made_at && ` Made ${formatDateTime(report.made_at, timezone, false)}.`}
        </span>
      }
      action={
        <>
          {canAsk && (
            <Hint content={state.underWay ? 'Its report is being made already' : 'Made now, to the last finished day, rather than tonight'} wrap={state.underWay}>
              <Button
                variant="outline"
                size="sm"
                leftIcon={<RotateCcw className="size-3.5" />}
                disabled={state.underWay}
                pending={ask.isPending}
                onClick={() => ask.mutate()}
              >
                Make it now
              </Button>
            </Hint>
          )}
          <ButtonLink href={report ? paperReportHref(owner) : null} size="sm" leftIcon={<FileText className="size-3.5" />}>
            Open the report
          </ButtonLink>
        </>
      }
    >
      <div className="space-y-3">
        <ErrorText error={ask.error} />
        {/* Asked for by the button above, or made in the evening: the first one opens here, its next one's digits move. */}
        <Fold open={report !== null}>
          <KpiGrid columns={4}>
            <KpiTile
              animate
              label="All its days"
              value={<SignedValue value={headline?.total_percent ?? null} kind="percent" />}
              hint={headline?.profit_loss !== null && headline?.profit_loss !== undefined ? <SignedValue value={headline.profit_loss} kind="money" /> : 'compounded'}
            />
            <KpiTile
              animate
              label="Trades"
              value={formatNumber(headline?.trades ?? null)}
              hint={headline?.win_rate !== null && headline?.win_rate !== undefined ? `${formatPercent(headline.win_rate, false, 0)} won` : undefined}
            />
            <KpiTile animate label="Worst drawdown" value={<SignedValue value={headline?.worst_drawdown ?? null} kind="percent" />} />
            <KpiTile
              animate
              label="Days traded"
              value={formatNumber(headline?.days_tested ?? null)}
              hint={typeof report?.signals === 'number' ? `${formatNumber(report.signals)} signal${report.signals === 1 ? '' : 's'}` : undefined}
            />
          </KpiGrid>
        </Fold>
        {versions && <p className="text-xs text-muted-foreground">{versions}</p>}
      </div>
    </Section>
  )
}

function referenceText(reference: BacktestPaperReference | null): string | null {
  if (!reference) return null
  return `${reference.days} tested day${reference.days === 1 ? '' : 's'}${reference.last_day ? ` to ${formatDay(reference.last_day)}` : ''}: Edge Watch judges its trades after that against it.`
}

/** A rule's run of reference, which Edge Watch judges its paper trades against, or the way to make one. */
export function Reference({ reference, ruleId }: { reference: BacktestPaperReference | null; ruleId: string }) {
  const text = referenceText(reference)
  if (!reference || !text) {
    return (
      <p className="text-xs text-muted-foreground">
        No reference run: <Link className="font-medium text-foreground underline-offset-4 hover:underline" to={`/backtests/new?rule=${ruleId}`}>start a run from this rule</Link>,
        then set it as the rule’s reference on its page.
      </p>
    )
  }
  return (
    <p className="text-xs text-muted-foreground">
      Its reference,{' '}
      <Link
        className="font-medium text-foreground underline-offset-4 hover:underline"
        to={`/backtests/${reference.run_id}`}
        data-page-name={reference.name ? '' : undefined}
      >
        {reference.name ?? 'a run made from it'}
      </Link>
      , {text}
    </p>
  )
}

function dayResult(day: BacktestPaperDay) {
  if (day.state === 'no_entry') return <span className="text-muted-foreground">No entry</span>
  if (day.state !== 'done') return <span className="text-muted-foreground">{STATE_LABEL[day.state]}</span>
  if (day.day_percent === null) return <span className="text-muted-foreground">—</span>
  return <SignedValue value={day.day_percent} kind="percent" />
}

/**
 * Each finished day traded on paper by a run of its own, newest first; one made with older backtest code says so,
 * and is made again while the rule is in shadow (`madeAgain`).
 */
export function PaperDays({ days, madeAgain }: { days: BacktestPaperDay[]; madeAgain: boolean }) {
  if (days.length === 0) return <p className="py-4 text-center text-sm text-muted-foreground">No day on paper yet: the first comes once the market is closed.</p>
  return (
    <Table density="compact" className="min-w-[26rem]">
      <caption className="sr-only">Its days on paper, newest first</caption>
      <TableHead>
        <TableRow>
          <TableHeaderCell>Day</TableHeaderCell>
          <TableHeaderCell numeric>On paper</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {days.map((day) => (
          <TableRow key={day.day}>
            <TableCell className="font-medium">
              <span className="inline-flex items-center gap-2">
                {day.run_id ? (
                  <Link className="underline-offset-2 hover:underline" to={`/backtests/${day.run_id}`}>
                    {formatDay(day.day)}
                  </Link>
                ) : (
                  formatDay(day.day)
                )}
                {day.stale && <OlderCodeBadge madeWith={day.made_with} madeAgain={madeAgain} />}
              </span>
            </TableCell>
            <TableCell className="text-right">{dayResult(day)}</TableCell>
            <TableCell numeric>{day.trades ?? '—'}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}
