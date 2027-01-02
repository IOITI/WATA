import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  AdvancedDataTable,
  DateRangeFilter,
  ExportButton,
  formatDay,
  formatNumber,
  formatPercent,
  KpiGrid,
  KpiTile,
  PageHeader,
  Panel,
  QueryState,
  rangeParams,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'
import type { ColumnDef, CsvColumn } from 'ioiti-ui'
import { useAddressRange } from 'ioiti-ui/react-router'
import { useMemo } from 'react'

import { DayCalendar } from '@/components/charts/Heatmaps'
import { CumulativeProfitChart, DailyProfitChart, ProfitLossLegend } from '@/components/charts/PerformanceCharts'
import { PageGroup } from '@/components/PageGroup'
import { ActionBadge } from '@/components/status'
import { useLandOnceDrawn } from '@/components/useLandOnceDrawn'
import { useSession } from '@/features/auth/auth-context'
import { mainTrack, verdictLine } from '@/features/edgeWatch/edgeWatch'
import { EdgeWatchPanel } from '@/features/edgeWatch/EdgeWatchPanel'
import { useEdgeWatchOwner } from '@/features/edgeWatch/useEdgeWatch'
import { closedPositionsHref } from '@/features/positions/tradesLinks'
import { api } from '@/lib/api'
import type { DailyPerformance, InstrumentPerformance, Performance } from '@/lib/types'

import { LivePaperPanel } from './LivePaperPanel'

const DAILY_COLUMNS: ColumnDef<DailyPerformance>[] = [
  {
    id: 'day',
    header: 'Day',
    accessorKey: 'day_date',
    sortable: true,
    // To the trades closed on it.
    cell: ({ row }) => (
      <TextLink variant="hover" data-page-name={undefined} href={closedPositionsHref({ from: row.day_date, to: row.day_date })}>
        {formatDay(row.day_date)}
      </TextLink>
    ),
  },
  { id: 'trades', header: 'Trades', accessorKey: 'trade_count', sortable: true, align: 'right' },
  { id: 'won', header: 'Won', accessorKey: 'win_count', sortable: true, align: 'right' },
  { id: 'lost', header: 'Lost', accessorKey: 'loss_count', sortable: true, align: 'right' },
  {
    id: 'profit_loss',
    header: 'Profit / loss',
    accessorKey: 'profit_loss',
    sortable: true,
    align: 'right',
    cell: ({ row }) => <SignedValue value={row.profit_loss} kind="money" />,
  },
  {
    id: 'performance',
    header: 'Day performance',
    accessorKey: 'performance_percent',
    sortable: true,
    align: 'right',
    cell: ({ row }) => <SignedValue value={row.performance_percent} kind="percent" />,
  },
  {
    id: 'cumulative',
    header: 'Cumulative',
    accessorKey: 'cumulative_profit_loss',
    sortable: true,
    align: 'right',
    cell: ({ row }) => <SignedValue value={row.cumulative_profit_loss} kind="money" />,
  },
]

const DAILY_CSV: CsvColumn<DailyPerformance>[] = [
  { header: 'day', value: (row) => row.day_date },
  { header: 'trades', value: (row) => row.trade_count },
  { header: 'won', value: (row) => row.win_count },
  { header: 'lost', value: (row) => row.loss_count },
  { header: 'profit_loss', value: (row) => row.profit_loss },
  { header: 'day_performance_percent', value: (row) => row.performance_percent },
  { header: 'cumulative_profit_loss', value: (row) => row.cumulative_profit_loss },
]

/** The instruments traded over some days, each leading to its trades of them. */
const instrumentColumns = (from: string | null, to: string | null): ColumnDef<InstrumentPerformance>[] => [
  {
    id: 'instrument',
    header: 'Instrument',
    accessorKey: 'instrument_name',
    sortable: true,
    cell: ({ row }) => (
      <TextLink variant="hover" data-page-name={undefined} href={closedPositionsHref({ from, to, search: row.instrument_name })}>
        {row.instrument_name}
      </TextLink>
    ),
  },
  {
    id: 'action',
    header: 'Direction',
    accessorKey: 'action',
    sortable: true,
    cell: ({ row }) => <ActionBadge action={row.action} />,
  },
  { id: 'trades', header: 'Trades', accessorKey: 'trade_count', sortable: true, align: 'right' },
  {
    id: 'profit_loss',
    header: 'Profit / loss',
    accessorKey: 'profit_loss',
    sortable: true,
    align: 'right',
    cell: ({ row }) => <SignedValue value={row.profit_loss} kind="money" />,
  },
]

/** What a day made, and the day, leading to the trades closed on it. */
function DayResult({ day }: { day: { day_date: string; profit_loss: number } }) {
  return (
    <>
      <SignedValue value={day.profit_loss} kind="money" /> on{' '}
      <TextLink className="whitespace-nowrap" href={closedPositionsHref({ from: day.day_date, to: day.day_date })}>{formatDay(day.day_date, false)}</TextLink>
    </>
  )
}

function Summary({ performance }: { performance: Performance }) {
  const { summary } = performance
  return (
    <KpiGrid>
      <KpiTile
        label="Profit and loss"
        value={<SignedValue value={summary.profit_loss} kind="money" className="font-semibold whitespace-nowrap" />}
        hint={`${formatNumber(summary.trade_count)} closed trade${summary.trade_count === 1 ? '' : 's'}`}
      />
      <KpiTile
        label="Win rate"
        value={formatPercent(summary.win_rate, false, 1)}
        hint={`${summary.win_count} won, ${summary.loss_count} lost`}
      />
      <KpiTile
        label="Winning days"
        value={
          <>
            {summary.winning_days}{' '}
            <span className="text-base font-normal text-muted-foreground">of {summary.trading_days}</span>
          </>
        }
        hint={
          summary.best_day && summary.worst_day ? (
            <>
              <span className="block">Best <DayResult day={summary.best_day} /></span>
              <span className="block">Worst <DayResult day={summary.worst_day} /></span>
            </>
          ) : (
            'No trading day in this range'
          )
        }
      />
      <KpiTile
        label="Average trade"
        value={<SignedValue value={summary.average_trade_percent} kind="percent" className="font-semibold" />}
        hint="Mean performance of a closed trade"
      />
    </KpiGrid>
  )
}

function ByDirection({ performance }: { performance: Performance }) {
  if (performance.by_action.length === 0) {
    return <p className="py-4 text-center text-sm text-muted-foreground">No closed trade in this range.</p>
  }
  return (
    // Its six columns are wider than the narrowest phones: they scroll in their own frame there.
    <Table density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Direction</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
          <TableHeaderCell numeric>Won</TableHeaderCell>
          <TableHeaderCell numeric>Lost</TableHeaderCell>
          <TableHeaderCell numeric>Average trade</TableHeaderCell>
          <TableHeaderCell numeric>Profit / loss</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {performance.by_action.map((entry) => (
          <TableRow key={entry.action}>
            <TableCell>
              <ActionBadge action={entry.action} />
            </TableCell>
            <TableCell numeric>{entry.trade_count}</TableCell>
            <TableCell numeric>{entry.win_count}</TableCell>
            <TableCell numeric>{entry.loss_count}</TableCell>
            <TableCell className="text-right">
              <SignedValue value={entry.average_percent} kind="percent" />
            </TableCell>
            <TableCell className="text-right whitespace-nowrap">
              <SignedValue value={entry.profit_loss} kind="money" />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/** Edge Watch's word on the real trades, in a line that leads to what it rests on, at the foot of the page. */
function EdgeWord({ enabled }: { enabled: boolean }) {
  const owner = useEdgeWatchOwner('live', enabled).data
  const track = owner ? mainTrack(owner) : undefined
  if (!track) return null
  return (
    <p className="text-sm text-text-secondary">
      Edge Watch, since the live reference: <TextLink href="#edge-watch">{verdictLine(track)}</TextLink>
    </p>
  )
}

/** How often the figures are read again: what QueryState counts the answers by. */
const EVERY_MS = 60_000

export function PerformancePage() {
  const { timezone, backtests_enabled: backtestsEnabled } = useSession()
  // The days, in the address (`?period=30`, `?period=2026-10-01..2026-10-31`): the last 90 by default.
  const [range, setRange] = useAddressRange('period', { default: 90 })
  const params = rangeParams(range)

  const performanceQuery = useQuery({
    queryKey: ['performance', params.from, params.to],
    queryFn: () => api.performance(params),
    refetchInterval: EVERY_MS,
    placeholderData: keepPreviousData,
  })
  const performance = performanceQuery.data

  // Most recent day first in the table; the charts read oldest to newest.
  const dailyNewestFirst = useMemo(() => [...(performance?.daily ?? [])].reverse(), [performance?.daily])
  // Largest losses and gains are what one looks for: the API sends them sorted by profit.
  const instruments = useMemo(() => [...(performance?.by_instrument ?? [])].reverse(), [performance?.by_instrument])
  const [from, to] = [performance?.from ?? null, performance?.to ?? null]
  const columns = useMemo(() => instrumentColumns(from, to), [from, to])
  // Edge Watch stands under what the days chosen give, which an address may name before they are read.
  useLandOnceDrawn(Boolean(performance))

  return (
    <>
      <PageHeader
        title="Performance"
        description={`Closed trades from the live database, by the day they closed in ${timezone}.`}
        actions={
          <>
            <DateRangeFilter value={range} onChange={setRange} />
            <ExportButton name="wata-daily-performance" rows={performance?.daily ?? []} columns={DAILY_CSV} />
          </>
        }
      />

      {/* A new range keeps the previous figures in place, dimmed, until its own arrive. */}
      <QueryState query={performanceQuery} every={EVERY_MS}>
        {(performance) => (
          <>
            <div className="space-y-3">
              <Summary performance={performance} />
              <EdgeWord enabled={backtestsEnabled} />
            </div>

            {performance.daily.length === 0 ? (
              <Panel>
                <p className="py-10 text-center text-sm text-muted-foreground">No closed trade in this range.</p>
              </Panel>
            ) : (
              <>
                <Panel
                  bar
                  expandable
                  title="Cumulative profit and loss"
                  description={
                    performance.from
                      ? 'Running total of realised profit, continuing from what was made before the range.'
                      : 'Running total of realised profit since the first trade.'
                  }
                >
                  <CumulativeProfitChart days={performance.daily} />
                </Panel>

                <Panel expandable title="Profit and loss per day" action={<ProfitLossLegend />}>
                  <DailyProfitChart days={performance.daily} />
                </Panel>

                <Panel
                  expandable
                  title="Calendar"
                  description="The same days by week, Monday at the top: gains and losses each by size."
                >
                  <DayCalendar
                    daily={performance.daily}
                    from={performance.from}
                    to={performance.to}
                    label="Profit and loss of each day, as a calendar"
                  />
                </Panel>
              </>
            )}

            <Panel title="Long and short" bodyClassName="pt-2">
              <ByDirection performance={performance} />
            </Panel>

            <AdvancedDataTable<DailyPerformance>
              title="Days"
              searchPlaceholder="Search…"
              emptyTitle="No trading day in this range"
              data={dailyNewestFirst}
              columns={DAILY_COLUMNS}
              getRowId={(row) => row.day_date}
              defaultPageSize={10}
              selectable={false}
            />

            <AdvancedDataTable<InstrumentPerformance>
              title="Instruments"
              searchPlaceholder="Search instrument…"
              emptyTitle="Nothing traded in this range"
              data={instruments}
              columns={columns}
              getRowId={(row) => `${row.instrument_name}-${row.action}`}
              defaultPageSize={10}
              selectable={false}
            />

            {/* What the days chosen say nothing of: last, apart. */}
            {backtestsEnabled && (
              <PageGroup
                id="still-working"
                title="Is it still working?"
                description="Every trade since the reference, and every day on paper, whatever the days chosen above."
              >
                <EdgeWatchPanel owner="live" enabled />
                <LivePaperPanel enabled withReference={false} />
              </PageGroup>
            )}
          </>
        )}
      </QueryState>
    </>
  )
}
