import { useQuery } from '@tanstack/react-query'
import {
  WorldClock,
  formatDateTime,
  formatDay,
  formatMoney,
  formatNumber,
  formatPercent,
  formatRelative,
  Freshness,
  Hint,
  ItemList,
  KpiTile,
  LiveList,
  LiveListItem,
  Meter,
  PageHeader,
  Panel,
  QueryState,
  SignedValue,
  Skeleton,
  StatCard,
  StatusBadge,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  toneOf,
  useNow,
  KpiGrid,
  Columns,
  Views,
} from 'ioiti-ui'
import { useMemo } from 'react'
import { Link } from 'react-router'

import { ActionBadge } from '@/components/status'
import { useSession } from '@/features/auth/auth-context'
import { dayHref, dayOffLine, nextDayOff } from '@/features/market/marketCalendarModel'
import { MARKET_CALENDAR_QUERY } from '@/features/market/marketCalendarQuery'
import { todayLine } from '@/features/marketDays/marketDays'
import { MARKET_DAYS_TODAY_QUERY } from '@/features/marketDays/marketDaysQuery'
import { ClosePositionButton } from '@/features/positions/ClosePositionButton'
import { LivePositionChart } from '@/features/positions/LivePositionChart'
import { PositionLiveValue } from '@/features/positions/PositionLiveValue'
import { api } from '@/lib/api'
import { actionLabel } from '@/lib/labels'
import type { Overview, Position } from '@/lib/types'

import { entryBlockers, openDirections, smallerOrder, upcomingNews } from './entryState'
import { cityOfZone, marketClock, NEW_YORK } from './marketClock'
import { PauseControl } from './PauseControl'

const PNL_TEXT = { positive: 'text-positive', negative: 'text-negative', neutral: undefined }

/** How often the day and the latest signals are read again: what QueryState and Freshness count the answers by. */
const EVERY_MS = 5_000

/**
 * The day's profit and loss, with the days before it that closed a trade as a line to scrub, day by day: the line
 * ends on today as it stands, the figure of the tile.
 */
function DayProfitTile({ overview }: { overview: Overview }) {
  const before = overview.recent_days.filter((day) => day.day_date !== overview.date)
  const closed = overview.day.closed_count
  return (
    <StatCard
      label="Day profit and loss"
      value={overview.day.profit_loss}
      trend={[...before.map((day) => day.profit_loss), overview.day.profit_loss]}
      trendLabels={[...before.map((day) => formatDay(day.day_date)), 'Today']}
      period={`${closed} closed trade${closed === 1 ? '' : 's'}`}
      format={(value) => formatMoney(value, 'EUR', true)}
      toneOf={(value) => PNL_TEXT[toneOf(value)]}
      color="var(--chart-series)"
    />
  )
}

/**
 * New York's time beside the session's, and the US open in the latter: the trading hours are New York's, and the
 * two cities change their clocks on different Sundays.
 */
function MarketClocks({ timeZone, now, className }: { timeZone: string; now: number; className?: string }) {
  const here = cityOfZone(timeZone)
  const cities = useMemo(
    () => [
      { id: 'new-york', name: 'New York', timeZone: NEW_YORK },
      { id: 'here', name: here, timeZone },
    ],
    [here, timeZone],
  )
  const { openHere, hoursApart } = marketClock(now, timeZone)
  return (
    <WorldClock
      cities={cities}
      size="sm"
      title={null}
      footer={`US OPEN ${openHere} ${here.toUpperCase()} · ${hoursApart} H APART`}
      className={className}
    />
  )
}

function DayPerformanceTile({ overview }: { overview: Overview }) {
  const { performance_percent: performance } = overview.day
  const { profit_target_percent: target, max_day_loss_percent: maxLoss } = overview.limits

  // The bar runs from zero to the limit on the side the day is on, and says so under it.
  let meter = null
  if (performance >= 0 && target) {
    meter = (
      <Meter
        ratio={performance / target}
        tone="success"
        label="Day performance against the target"
        scale={['0%', `target ${formatPercent(target, true)}`]}
      />
    )
  } else if (performance < 0 && maxLoss) {
    meter = (
      <Meter
        ratio={performance / maxLoss}
        tone="danger"
        label="Day loss against the maximum loss"
        scale={['0%', `stop ${formatPercent(maxLoss, true)}`]}
      />
    )
  }

  return (
    <KpiTile
      label="Day performance"
      value={<SignedValue value={performance} kind="percent" className="font-semibold" />}
      hint="Compounded over the closed trades"
    >
      {meter}
    </KpiTile>
  )
}

function TradesTile({ overview }: { overview: Overview }) {
  const count = overview.day.trade_count
  const limit = overview.limits.max_trades_per_day
  if (limit <= 0) {
    return <KpiTile label="Trades today" value={formatNumber(count)} hint="No daily limit" />
  }
  return (
    <KpiTile
      label="Trades today"
      value={
        <>
          {formatNumber(count)} <span className="text-base font-normal text-muted-foreground">of {limit}</span>
        </>
      }
      hint={count >= limit ? 'Limit reached: no new entry today' : `${limit - count} left`}
    >
      <Meter ratio={count / limit} tone={count >= limit ? 'warning' : 'neutral'} label="Trades against the daily limit" />
    </KpiTile>
  )
}

/**
 * Would a signal that opens a position be traded right now? The answer the
 * pause, the trading hours, the daily limits and the cooldown give together,
 * with the first thing holding it back.
 */
function NextEntryTile({ overview, now }: { overview: Overview; now: number }) {
  const blockers = entryBlockers(overview, now)
  const blocked = blockers.length > 0
  const duplicates = openDirections(overview).map((direction) => actionLabel(direction).toLowerCase())
  const news = upcomingNews(overview, now)
  const open =
    duplicates.length > 0
      ? `Except another ${duplicates.join(' or ')} signal: that position is already open`
      : 'Not paused, in trading hours, within the daily limits, no cooldown'
  const said = [open, smallerOrder(overview), news].filter(Boolean).join('. ')
  return (
    <KpiTile
      label="Next entry"
      value={blocked ? <span className="text-warning">Blocked</span> : <span className="text-positive">Open</span>}
      hint={blocked ? undefined : said}
    >
      {/* Every reason, not the first one only: lifting one must not look like it opens entries. It goes as it is lifted. */}
      <ItemList className="space-y-0.5 text-xs text-muted-foreground">
        {blockers.map((blocker) => (
          <li key={blocker.code}>{blocker.reason}</li>
        ))}
      </ItemList>
      <NextDayOff />
      <TodaySession />
    </KpiTile>
  )
}

/**
 * The next day the US market closes, or closes early (a closed date of config.json too), leading to its line of the
 * Market calendar. Nothing while the calendar is read or cannot be: the tile says what holds entries back now.
 */
function NextDayOff() {
  const calendar = useQuery(MARKET_CALENDAR_QUERY).data
  const next = calendar ? nextDayOff(calendar) : null
  if (!calendar) return null
  return (
    <p className="mt-1 text-xs text-muted-foreground">
      {next ? (
        <>
          Next day off:{' '}
          <Link className="underline underline-offset-2" to={dayHref(next.day)}>
            {dayOffLine(next, calendar.today)}
          </Link>
        </>
      ) : (
        <Link className="underline underline-offset-2" to="/market-calendar">
          No day off known ahead: Market calendar
        </Link>
      )}
    </p>
  )
}

/**
 * What today's session of the index looks like so far, or the type of its window that is over, leading to its panel
 * of Market days. It describes: no rule reads it, and the tile's answer does not depend on it. Nothing on a day
 * without a session, before it starts, or while it cannot be read.
 */
function TodaySession() {
  const today = useQuery(MARKET_DAYS_TODAY_QUERY).data
  const line = today ? todayLine(today) : null
  if (!line) return null
  const link = (
    <Link className="underline underline-offset-2" to={line.href}>
      {line.text}
    </Link>
  )
  return (
    <p className="mt-1 text-xs text-muted-foreground">
      Today's session: {line.hint ? <Hint content={`${line.hint} It decides nothing: no rule reads it.`}>{link}</Hint> : link}
    </p>
  )
}

interface OpenPositionsProps {
  positions: Position[]
  timeZone: string
  actionsEnabled: boolean
}

function OpenPositions({ positions, timeZone, actionsEnabled }: OpenPositionsProps) {
  if (positions.length === 0) {
    return <p className="py-6 text-center text-sm text-muted-foreground">No open position.</p>
  }
  return (
    <>
      {/* On a phone, what matters first without scrolling sideways: what it is, what it is worth now, the way out. */}
      <LiveList aria-label="Open positions" className="text-xs sm:hidden">
        {positions.map((position) => (
          <LiveListItem key={position.position_id} className="space-y-2 py-3">
            <div className="flex items-start justify-between gap-3">
              <p className="min-w-0 font-medium">{position.instrument_name ?? '—'}</p>
              <ActionBadge action={position.action} />
            </div>
            <div className="flex items-end justify-between gap-3">
              <p className="text-muted-foreground">
                {formatNumber(position.position_amount)} at{' '}
                {formatMoney(position.position_open_price, position.instrument_currency)}
                <br />
                since {formatDateTime(position.execution_time_open, timeZone, false)}
              </p>
              <PositionLiveValue position={position} timeZone={timeZone} />
            </div>
            {actionsEnabled && <ClosePositionButton position={position} />}
          </LiveListItem>
        ))}
      </LiveList>
      <OpenPositionsTable positions={positions} timeZone={timeZone} actionsEnabled={actionsEnabled} />
    </>
  )
}

function OpenPositionsTable({ positions, timeZone, actionsEnabled }: OpenPositionsProps) {
  return (
    <Table aria-label="Open positions" density="compact" wrapperClassName="hidden sm:block" className="min-w-[40rem]">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Instrument</TableHeaderCell>
          <TableHeaderCell>Direction</TableHeaderCell>
          <TableHeaderCell numeric>Quantity</TableHeaderCell>
          <TableHeaderCell numeric>Open price</TableHeaderCell>
          <TableHeaderCell>Opened</TableHeaderCell>
          <TableHeaderCell numeric>Now</TableHeaderCell>
          <TableHeaderCell numeric>Best so far</TableHeaderCell>
          {actionsEnabled && <TableHeaderCell />}
        </TableRow>
      </TableHead>
      <TableBody live>
        {positions.map((position) => (
          <TableRow key={position.position_id}>
            <TableCell className="max-w-[18rem] truncate font-medium">{position.instrument_name ?? '—'}</TableCell>
            <TableCell>
              <ActionBadge action={position.action} />
            </TableCell>
            <TableCell numeric>{formatNumber(position.position_amount)}</TableCell>
            <TableCell numeric>{formatMoney(position.position_open_price, position.instrument_currency)}</TableCell>
            <TableCell>{formatDateTime(position.execution_time_open, timeZone)}</TableCell>
            <TableCell numeric>
              <PositionLiveValue position={position} timeZone={timeZone} />
            </TableCell>
            <TableCell numeric>
              <SignedValue value={position.position_max_performance_percent} kind="percent" />
            </TableCell>
            {actionsEnabled && (
              <TableCell className="text-right">
                <ClosePositionButton position={position} />
              </TableCell>
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function LatestSignals({ timeZone, now }: { timeZone: string; now: number }) {
  const signalsQuery = useQuery({ queryKey: ['signals'], queryFn: api.signals, refetchInterval: EVERY_MS })

  return (
    <QueryState
      query={signalsQuery}
      every={EVERY_MS}
      skeleton={<Skeleton className="h-20 w-full" />}
      isEmpty={({ items }) => items.length === 0}
      empty={<p className="py-6 text-center text-sm text-muted-foreground">No signal since the web server started.</p>}
    >
      {({ items: signals }) => (
        <LiveList aria-label="Latest signals" className="text-xs">
          {signals.slice(0, 6).map((signal) => (
            <LiveListItem key={signal.signal_uuid} className="flex items-center justify-between gap-3">
              <span className="flex min-w-0 items-center gap-2">
                <ActionBadge action={signal.action} />
                <span className="truncate font-medium">{signal.indice}</span>
              </span>
              <span className="shrink-0 text-muted-foreground" title={formatDateTime(signal.received_timestamp, timeZone)}>
                {formatRelative(signal.received_timestamp, now)}
              </span>
            </LiveListItem>
          ))}
        </LiveList>
      )}
    </QueryState>
  )
}

function Services() {
  // Same query as the status in the top bar: one request serves both.
  const healthQuery = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: 15_000 })

  return (
    <QueryState query={healthQuery} skeleton={<Skeleton className="h-32 w-full" />}>
      {(health) => (
        <ul className="divide-y divide-border/40 text-xs">
          {health.services.map((service) => (
            <li key={service.id} className="flex items-center justify-between gap-3 py-2.5">
              <span className="min-w-0">
                <span className="font-medium">{service.name}</span>
                <span className="block truncate text-muted-foreground" title={service.detail}>
                  {service.detail}
                </span>
              </span>
              <StatusBadge status={service.status} />
            </li>
          ))}
        </ul>
      )}
    </QueryState>
  )
}

export function DashboardPage() {
  const { timezone, actions_enabled: actionsEnabled } = useSession()
  const now = useNow(1_000)
  const overviewQuery = useQuery({ queryKey: ['overview'], queryFn: api.overview, refetchInterval: EVERY_MS })
  const overview = overviewQuery.data

  return (
    <>
      <PageHeader
        title="Dashboard"
        description={overview ? `${formatDay(overview.date)} · ${overview.timezone}` : 'Today'}
        actions={
          <>
            <Freshness query={overviewQuery} every={EVERY_MS} />
            <MarketClocks timeZone={timezone} now={now} className="hidden sm:block" />
            {overview && overview.entries_paused_since === null && (
              <PauseControl pausedSince={null} timeZone={timezone} actionsEnabled={actionsEnabled} />
            )}
          </>
        }
      />

      <QueryState
        query={overviewQuery}
        every={EVERY_MS}
        skeleton={
          <KpiGrid>
            {[0, 1, 2, 3].map((index) => (
              <Skeleton key={index} className="h-[7.5rem] rounded-2xl" />
            ))}
          </KpiGrid>
        }
      >
        {(overview) => (
          <>
            {overview.entries_paused_since !== null && (
              <PauseControl
                pausedSince={overview.entries_paused_since}
                pausedByGuard={overview.entries_paused_by_account_guard ?? null}
                pausedByEdgeGuard={overview.entries_paused_by_edge_guard ?? null}
                timeZone={timezone}
                actionsEnabled={actionsEnabled}
              />
            )}
            <KpiGrid>
              <DayProfitTile overview={overview} />
              <DayPerformanceTile overview={overview} />
              <TradesTile overview={overview} />
              <NextEntryTile overview={overview} now={now} />
            </KpiGrid>
            <MarketClocks timeZone={timezone} now={now} className="sm:hidden" />

            <Panel
              bar
              title="Open positions"
              description="“Now” is what the position monitor last saw, published every few seconds: performance, unrealised profit or loss, and the bid."
              action={
                <Link to="/positions" className="text-xs text-muted-foreground hover:text-foreground">
                  All positions
                </Link>
              }
              bodyClassName="pt-2"
            >
              {/* The first position takes the place of the words that there is none, and the words the last one's. */}
              <Views value={overview.open_positions.length > 0 ? 'some' : 'none'}>
                <OpenPositions positions={overview.open_positions} timeZone={timezone} actionsEnabled={actionsEnabled} />
                {overview.open_positions.length > 0 && (
                  <Columns density="compact" className="mt-4">
                    {overview.open_positions.map((position) => (
                      <LivePositionChart key={position.position_id} position={position} />
                    ))}
                  </Columns>
                )}
              </Views>
            </Panel>
          </>
        )}
      </QueryState>

      <Columns density="compact">
        <Panel
          title="Latest signals"
          description="The most recent signal per indice held by the web server."
          action={
            <Link to="/signals" className="text-xs text-muted-foreground hover:text-foreground">
              Signals
            </Link>
          }
          bodyClassName="pt-2"
        >
          <LatestSignals timeZone={timezone} now={now} />
        </Panel>
        <Panel
          title="Services"
          action={
            <Link to="/system" className="text-xs text-muted-foreground hover:text-foreground">
              System
            </Link>
          }
          bodyClassName="pt-2"
        >
          <Services />
        </Panel>
      </Columns>
    </>
  )
}
