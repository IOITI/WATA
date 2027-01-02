import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  DateRangeFilter,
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
} from 'ioiti-ui'
import { useAddressRange } from 'ioiti-ui/react-router'

import { PageGroup } from '@/components/PageGroup'
import { WeekdayHourHeatmap } from '@/components/charts/Heatmaps'
import { ProfitByGroupChart, ProfitLossLegend } from '@/components/charts/PerformanceCharts'
import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import type { Exits, GroupStats, NamedGroupStats } from '@/lib/types'

function GroupTable<T extends GroupStats>({
  groups,
  header,
  label,
}: {
  groups: T[]
  header: string
  label: (group: T) => string
}) {
  return (
    <Table density="compact" className="sm:min-w-[36rem]">
      <TableHead>
        <TableRow>
          <TableHeaderCell>{header}</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
          <TableHeaderCell numeric>Win rate</TableHeaderCell>
          <TableHeaderCell numeric>Average result</TableHeaderCell>
          <TableHeaderCell numeric>Average best level</TableHeaderCell>
          <TableHeaderCell numeric>Profit / loss</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {groups.map((group) => (
          <TableRow key={label(group)}>
            <TableCell className="whitespace-nowrap font-medium">{label(group)}</TableCell>
            <TableCell numeric>{group.trade_count}</TableCell>
            <TableCell numeric>{formatPercent(group.win_rate, false, 0)}</TableCell>
            <TableCell className="text-right">
              <SignedValue value={group.average_percent} kind="percent" />
            </TableCell>
            <TableCell className="text-right">
              <SignedValue value={group.average_best_percent} kind="percent" />
            </TableCell>
            <TableCell className="text-right whitespace-nowrap">
              <SignedValue value={group.profit_loss} kind="money" />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function hourLabel(hour: number): string {
  return `${String(hour).padStart(2, '0')}h`
}

/** The groups that hold a trade, in their order. */
function held(groups: NamedGroupStats[]): NamedGroupStats[] {
  return groups.filter((group) => group.trade_count > 0)
}

const named = (group: NamedGroupStats) => group.group

/** How the trades ended first, then what they were bought on: the second says nothing of an exit. */
function ExitsContent({ exits }: { exits: Exits }) {
  const { summary } = exits
  if (summary.trade_count === 0) {
    return (
      <Panel>
        <p className="py-10 text-center text-sm text-muted-foreground">No closed trade in this range.</p>
      </Panel>
    )
  }
  const holding = exits.by_holding_time.filter((bucket) => bucket.trade_count > 0)
  const { breakdowns } = exits

  return (
    <>
      <KpiGrid>
        <KpiTile
          label="Average result"
          value={<SignedValue value={summary.average_percent} kind="percent" className="font-semibold" />}
          hint={`${formatNumber(summary.trade_count)} closed trades`}
        />
        <KpiTile
          label="Average best level"
          value={<SignedValue value={summary.average_best_percent} kind="percent" className="font-semibold" />}
          hint="The highest performance a trade reached while open"
        />
        <KpiTile
          label="Given back"
          value={summary.average_given_back === null ? '—' : `${summary.average_given_back.toFixed(2)} pts`}
          hint="Average gap between the best level and the close"
        />
        <KpiTile
          label="In profit, closed at a loss"
          value={formatPercent(summary.turned_negative_percent, false, 0)}
          hint={`${summary.turned_negative_count} trades went positive, then closed negative`}
        />
      </KpiGrid>

      <PageGroup id="ended" title="How they ended">
        <Panel
          bar
          title="By exit"
          description="What closed the trades: the monitor's rules, a signal or the end of day, the operator, or Saxo itself."
          bodyClassName="pt-2"
        >
          <GroupTable groups={exits.by_reason} header="Exit" label={(group) => group.reason} />
        </Panel>

        {breakdowns?.by_decided_on && (
          <Panel
            title="By what decided the exit"
            description="Saxo's quote, or the turbo's bid estimated from the index between two of Saxo's quotes."
            bodyClassName="pt-2"
          >
            <GroupTable groups={held(breakdowns.by_decided_on)} header="Decided on" label={named} />
          </Panel>
        )}

        <Panel title="By holding time" bodyClassName="pt-2">
          <GroupTable groups={holding} header="Held for" label={(group) => group.bucket} />
        </Panel>

        {breakdowns && (
          <Panel title="By the worst it reached" description="How far under its open a trade went before it closed: recorded since v0.48.0." bodyClassName="pt-2">
            <GroupTable groups={held(breakdowns.by_worst)} header="Worst" label={named} />
          </Panel>
        )}
      </PageGroup>

      <PageGroup id="bought" title="What they were bought on">
        <Panel
          expandable
          title="By hour of entry"
          description={`Profit and loss of the trades opened in each hour (${exits.timezone}).`}
          action={<ProfitLossLegend profit="Profit" loss="Loss" />}
        >
          <ProfitByGroupChart groups={exits.by_hour} label={(group) => hourLabel(group.hour)} />
          <div className="mt-4">
            <GroupTable groups={exits.by_hour} header="Hour" label={(group) => hourLabel(group.hour)} />
          </div>
        </Panel>

        <Panel
          expandable
          title="By weekday and hour of entry"
          description={`Profit and loss of the trades opened in each hour of each weekday (${exits.timezone}).`}
        >
          <WeekdayHourHeatmap rows={exits.by_weekday_hour} label="Profit and loss of the trades by weekday and hour of entry" />
        </Panel>

        {breakdowns && (
          <>
            <Panel
              title="By the signal's confidence"
              description="Does the confidence a signal came with say anything of its result?"
              bodyClassName="pt-2"
            >
              <GroupTable groups={held(breakdowns.by_confidence)} header="Confidence" label={named} />
            </Panel>
            <Panel
              title="By where the signal came from"
              description="One of WATA's signal rules, or TradingView's alerts and the signals sent by hand, which the journal does not tell apart."
              bodyClassName="pt-2"
            >
              <GroupTable groups={held(breakdowns.by_source)} header="Source" label={named} />
            </Panel>
            <Panel
              title="By the turbo's price at entry"
              description="The cheaper the turbo, the nearer its knock-out and the more each point of the index moves it."
              bodyClassName="pt-2"
            >
              <GroupTable groups={held(breakdowns.by_open_price)} header="Price at entry (€)" label={named} />
            </Panel>
            <Panel
              title="By the signal's delay"
              description="From the signal's own time to the trader's decision: TradingView's alert and its delivery are in it."
              bodyClassName="pt-2"
            >
              <GroupTable groups={held(breakdowns.by_signal_delay)} header="Delay" label={named} />
            </Panel>
          </>
        )}
      </PageGroup>
    </>
  )
}

/** How often the exits are read again: what QueryState counts the answers by. */
const EVERY_MS = 120_000

export function ExitsPage() {
  const { timezone } = useSession()
  // The days, in the address (`?period=30`): the last 90 by default.
  const [range, setRange] = useAddressRange('period', { default: 90 })
  const params = rangeParams(range)

  const exitsQuery = useQuery({
    queryKey: ['exits', params.from, params.to],
    queryFn: () => api.exits(params),
    refetchInterval: EVERY_MS,
    placeholderData: keepPreviousData,
  })

  return (
    <>
      <PageHeader
        title="Exits"
        description={`How closed trades ended, by the day they closed in ${timezone}.`}
        actions={<DateRangeFilter value={range} onChange={setRange} />}
      />
      {/* A new range keeps the previous figures in place, dimmed, until its own arrive. */}
      <QueryState query={exitsQuery} every={EVERY_MS}>{(exits) => <ExitsContent exits={exits} />}</QueryState>
    </>
  )
}
