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
  ShowMore,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { FileText, RotateCcw } from 'lucide-react'
import { useId, useState } from 'react'
import { Link } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import { anotherRule, paperVerdict } from '@/features/edgeWatch/edgeWatch'
import { api } from '@/lib/api'
import type { BacktestPaperDay, BacktestPaperEntry, BacktestPaperReference, EdgeOwner } from '@/lib/types'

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
      <p className="text-sm text-muted-foreground">
        No reference run: <Link className="font-medium text-foreground underline-offset-4 hover:underline" to={`/backtests/new?rule=${ruleId}`}>start a run from this rule</Link>,
        then set it as the rule’s reference on its page.
      </p>
    )
  }
  return (
    <p className="text-sm text-muted-foreground">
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

/**
 * Whether what is traded on paper still looks like its reference, in Edge Watch's words, and where it says why; null
 * without a reference, which `Reference` then says how to choose.
 */
export function PaperHolds({ edge, whyHref }: { edge: EdgeOwner | undefined; whyHref: string }) {
  const verdict = paperVerdict(edge)
  const track = edge?.tracks.paper
  if (!verdict || !track) return null
  const another = anotherRule(track)
  return (
    <p className="text-sm">
      Edge Watch: <span className="font-medium">{verdict.text}</span>.{' '}
      {another && <span className="text-warning">But {another}. </span>}
      <TextLink href={whyHref}>Why</TextLink>
    </p>
  )
}

function dayResult(day: BacktestPaperDay) {
  if (day.state === 'no_entry') return <span className="text-muted-foreground">No entry</span>
  if (day.state !== 'done') return <span className="text-muted-foreground">{STATE_LABEL[day.state]}</span>
  if (day.day_percent === null) return <span className="text-muted-foreground">—</span>
  return <SignedValue value={day.day_percent} kind="percent" />
}

/** The days on paper shown before the others are asked for: two weeks. */
export const NEWEST_DAYS = 10

/** Under a list of days on paper cut to its newest: how many there are, and the others. */
export function MoreDays({ id, shown, total, all, onAll }: { id: string; shown: number; total: number; all: boolean; onAll: (all: boolean) => void }) {
  return (
    <ShowMore className="pt-2" shown={shown} total={total} controls={id} onShowAll={() => onAll(true)} onShowFewer={all && total > NEWEST_DAYS ? () => onAll(false) : undefined}>
      {all ? `All ${total} days.` : `The newest ${shown} of ${total} days.`}
    </ShowMore>
  )
}

/**
 * Each finished day traded on paper by a run of its own, the newest first and the others on demand; one made with older
 * backtest code says so, and is made again while the rule is in shadow (`madeAgain`).
 */
export function PaperDays({ days, madeAgain }: { days: BacktestPaperDay[]; madeAgain: boolean }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const shown = all ? days : days.slice(0, NEWEST_DAYS)
  if (days.length === 0) return <p className="py-4 text-center text-sm text-muted-foreground">No day on paper yet: the first comes once the market is closed.</p>
  return (
    <div>
      <Table id={id} density="compact" className="min-w-[26rem]">
        <caption className="sr-only">Its days on paper, newest first</caption>
        <TableHead>
          <TableRow>
            <TableHeaderCell>Day</TableHeaderCell>
            <TableHeaderCell numeric>On paper</TableHeaderCell>
            <TableHeaderCell numeric>Trades</TableHeaderCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {shown.map((day) => (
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
      <MoreDays id={id} shown={shown.length} total={days.length} all={all} onAll={setAll} />
    </div>
  )
}
