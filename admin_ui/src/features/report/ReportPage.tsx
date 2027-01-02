import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ButtonLink, formatDay, formatMoney, formatNumber, formatPercent, KpiGrid, KpiTile, PageHeader, Panel, QueryState, SignedValue, StatCard, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow, TextLink, useNow } from 'ioiti-ui'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useSearchParams } from 'react-router'

import { BalanceChart } from '@/components/charts/PerformanceCharts'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict } from '@/features/agent/AgentVerdict'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { localDay } from '@/features/backtests/model'
import { closedPositionsHref } from '@/features/positions/tradesLinks'
import { nextWeekday } from '@/features/ta/data/wataBars'
import { api } from '@/lib/api'
import type { MilestoneProjection, Report, TradeSummary } from '@/lib/types'

interface PeriodRow {
  label: string
  summary: TradeSummary
}

/** No losing trade makes the factor infinite, which the server sends as null. */
function profitFactor(summary: TradeSummary): string {
  if (summary.trade_count === 0) return '—'
  if (summary.profit_factor === null) return summary.wins > 0 ? 'no loss' : '—'
  return summary.profit_factor.toFixed(2)
}

function PeriodTable({ rows, periodHeader }: { rows: PeriodRow[]; periodHeader: string }) {
  if (rows.length === 0) {
    return <p className="py-4 text-center text-sm text-muted-foreground">No closed trade yet.</p>
  }
  return (
    <Table density="compact" className="min-w-[44rem] whitespace-nowrap">
      <TableHead>
        <TableRow>
          <TableHeaderCell>{periodHeader}</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
          <TableHeaderCell numeric>Win rate</TableHeaderCell>
          <TableHeaderCell numeric>Net profit</TableHeaderCell>
          <TableHeaderCell numeric>Compounded</TableHeaderCell>
          <TableHeaderCell numeric>Profit factor</TableHeaderCell>
          <TableHeaderCell numeric>Max drawdown</TableHeaderCell>
          <TableHeaderCell numeric>Average win</TableHeaderCell>
          <TableHeaderCell numeric>Average loss</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map(({ label, summary }) => (
          <TableRow key={label}>
            <TableCell className="font-medium">{label}</TableCell>
            <TableCell numeric>{summary.trade_count}</TableCell>
            <TableCell numeric>
              {summary.trade_count > 0 ? formatPercent(summary.win_rate, false, 0) : '—'}
            </TableCell>
            <TableCell className="text-right">
              <SignedValue value={summary.net_profit} kind="money" />
            </TableCell>
            <TableCell className="text-right">
              <SignedValue value={summary.compounded_percent} kind="percent" />
            </TableCell>
            <TableCell numeric>{profitFactor(summary)}</TableCell>
            <TableCell className="text-right">
              <SignedValue value={summary.max_drawdown} kind="percent" />
            </TableCell>
            <TableCell className="text-right">
              <SignedValue value={summary.avg_win} kind="percent" />
            </TableCell>
            <TableCell className="text-right">
              <SignedValue value={summary.avg_loss} kind="percent" />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Milestones({ report }: { report: Report }) {
  const { weekly, monthly } = report.milestones
  if (report.current_balance === null) {
    return (
      <p className="text-sm text-muted-foreground">
        Projections start from the account value, which is recorded with each daily report. None has been recorded
        yet.
      </p>
    )
  }
  if (weekly.length === 0 && monthly.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No projection: the average weekly and monthly returns are not positive, or every milestone is already passed.
      </p>
    )
  }
  const monthlyByMilestone = new Map(monthly.map((projection) => [projection.milestone, projection]))
  const weeklyByMilestone = new Map(weekly.map((projection) => [projection.milestone, projection]))
  const milestones = [...new Set([...weekly, ...monthly].map((projection) => projection.milestone))].sort((a, b) => a - b)

  const cell = (projection: MilestoneProjection | undefined) =>
    projection ? (
      <>
        {formatDay(projection.date)}
        {!projection.within_horizon && <span className="text-muted-foreground"> (beyond 5 years)</span>}
      </>
    ) : (
      '—'
    )

  return (
    <Table density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Account value</TableHeaderCell>
          <TableHeaderCell>At the average weekly return</TableHeaderCell>
          <TableHeaderCell>At the average monthly return</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {milestones.map((milestone) => (
          <TableRow key={milestone}>
            <TableCell className="font-medium tabular-nums">{formatMoney(milestone)}</TableCell>
            <TableCell>{cell(weeklyByMilestone.get(milestone))}</TableCell>
            <TableCell>{cell(monthlyByMilestone.get(milestone))}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function ReportContent({ report, today }: { report: Report; today: string }) {
  const cumulative: PeriodRow[] = Object.values(report.cumulative)
    .sort((a, b) => a.days - b.days)
    .map((period) => ({ label: `Last ${period.days} days`, summary: period }))
  const weeks: PeriodRow[] = report.last_10_weeks
    .filter((week) => week.trade_count > 0)
    .map((week) => ({ label: `${week.week_label} · from ${formatDay(week.week_start, false)}`, summary: week }))
  const months: PeriodRow[] = report.last_12_months.map((month) => ({
    label: `${month.month_label} ${month.year}`,
    summary: month,
  }))
  const years: PeriodRow[] = report.last_5_years.map((year) => ({ label: String(year.year), summary: year }))
  const date = report.report_date.slice(0, 10)
  const trades: PeriodRow[] = [
    { label: 'All', summary: report.daily_summary },
    { label: 'Long', summary: report.by_direction.long },
    { label: 'Short', summary: report.by_direction.short },
  ]

  return (
    <>
      <Panel
        bar
        title={date === today ? 'Today' : `The day of ${formatDay(date)}`}
        action={report.daily_summary.trade_count > 0 ? <TextLink className="text-sm" href={closedPositionsHref({ from: date, to: date })}>See the trades</TextLink> : undefined}
        bodyClassName="pt-2"
      >
        <PeriodTable rows={trades} periodHeader="Trades of the day" />
      </Panel>

      <KpiGrid>
        {report.current_balance !== null && report.balance_history.length >= 2 ? (
          // Its value at each daily report, to scrub, and how far it moved since the first of them.
          <StatCard
            label="Account value"
            value={report.current_balance}
            trend={report.balance_history.map((point) => point.total_value)}
            trendLabels={report.balance_history.map((point) => formatDay(point.date_day))}
            previous={report.balance_history[0].total_value}
            period={`Since ${formatDay(report.balance_history[0].date_day)}, one value per daily report`}
            format={(value) => formatMoney(value)}
            color="var(--chart-series)"
          />
        ) : (
          <KpiTile
            label="Account value"
            value={formatMoney(report.current_balance)}
            hint={
              report.balance_recorded_on
                ? `Recorded with the daily report of ${formatDay(report.balance_recorded_on)}`
                : 'Recorded with each daily report; none yet'
            }
          />
        )}
        <KpiTile
          label="Winning days in a row"
          value={formatNumber(report.streak.current_streak)}
          hint={`Best run: ${report.streak.best_streak}`}
        />
        <KpiTile
          label="Average week"
          value={<SignedValue value={report.averages.weekly_percent} kind="percent" className="font-semibold" />}
          hint="Compounded return, weeks without a trade count as 0%"
        />
        <KpiTile
          label="Average month"
          value={<SignedValue value={report.averages.monthly_percent} kind="percent" className="font-semibold" />}
          hint={`Average year: ${formatPercent(report.averages.yearly_percent, true)}`}
        />
      </KpiGrid>

      <Panel
        expandable={report.balance_history.length >= 2}
        title="Account value"
        description="Total value at Saxo (cash and open positions), one point per daily report."
      >
        {report.balance_history.length >= 2 ? (
          <BalanceChart points={report.balance_history} />
        ) : (
          <p className="py-8 text-center text-sm text-muted-foreground">
            {report.balance_history.length === 0
              ? 'No value recorded yet: the first one comes with the next daily report.'
              : 'One value recorded so far: the curve starts with the second daily report.'}
          </p>
        )}
      </Panel>

      <Panel title="Recent periods" bodyClassName="pt-2">
        <PeriodTable rows={cumulative} periodHeader="Period" />
      </Panel>
      <Panel title="Weeks" description="The last ten weeks, but those without a closed trade." bodyClassName="pt-2">
        <PeriodTable rows={weeks} periodHeader="Week" />
      </Panel>
      <Panel title="Months" bodyClassName="pt-2">
        <PeriodTable rows={months} periodHeader="Month" />
      </Panel>
      <Panel title="Years" bodyClassName="pt-2">
        <PeriodTable rows={years} periodHeader="Year" />
      </Panel>

      <Panel
        title="Milestones"
        description="When the account would reach each milestone if each week, or each month, were the average one so far, every trade counted as the whole account. A projection, not a forecast."
        bodyClassName="pt-3"
      >
        <Milestones report={report} />
      </Panel>
    </>
  )
}

/** The day the address names (the AI agent links to a day so), or null for today's report. */
function reportDay(params: URLSearchParams): string | null {
  const day = params.get('day')
  return day && /^\d{4}-\d{2}-\d{2}$/.test(day) ? day : null
}

/** The report of the weekday before or after the day shown: `p` and `n` too, as on a day of a backtest. None after today. */
function DaySteps({ shown, today, now }: { shown: string; today: string; now: number }) {
  const after = nextWeekday(shown, 1)
  // The page alone is of UTC's day, as the services count it: still the day before, just after midnight.
  const alone = new Date(now).toISOString().slice(0, 10)
  const href = (day: string) => (day === alone ? '/report' : `/report?day=${day}`)
  return (
    <>
      <ButtonLink href={href(nextWeekday(shown, -1))} rel="prev" shortcut="p" size="sm" variant="outline" leftIcon={<ChevronLeft className="size-3.5" />}>
        Day before
      </ButtonLink>
      <ButtonLink href={after > today ? undefined : href(after)} rel="next" shortcut="n" size="sm" variant="outline" rightIcon={<ChevronRight className="size-3.5" />}>
        Day after
      </ButtonLink>
    </>
  )
}

export function ReportPage() {
  const { timezone } = useSession()
  const [params] = useSearchParams()
  const day = reportDay(params)
  const now = useNow(60_000)
  const today = localDay(new Date(now).toISOString(), timezone)
  // Today's changes; the report of a day that is over does not.
  const every = day ? false : 120_000
  const reportQuery = useQuery({
    queryKey: ['report', day],
    queryFn: () => api.report(day ?? undefined),
    refetchInterval: every,
    // From one day to the next, the one before stays there, dimmed.
    placeholderData: keepPreviousData,
  })
  const report = reportQuery.data
  // The day asked for, whose report may still be on its way.
  const shown = day ?? report?.report_date.slice(0, 10)

  return (
    <>
      <PageHeader
        title="Report"
        description={
          report
            ? `The figures of the daily Telegram report, as of ${formatDay(report.report_date)}.`
            : 'The figures of the daily Telegram report.'
        }
        actions={shown ? (
          <>
            <DaySteps shown={shown} today={today} now={now} />
            {day && <ButtonLink href="/report" size="sm" variant="ghost">Today&apos;s report</ButtonLink>}
            <AskAgentLink subject={{ kind: 'day', id: shown }} label="Ask about the day" />
          </>
        ) : undefined}
      />
      {shown && <AgentVerdict about={`day:${shown}`} className="mb-4" />}
      <QueryState query={reportQuery} every={every}>
        {(report) => <ReportContent report={report} today={today} />}
      </QueryState>
      <AgentSheet />
    </>
  )
}
