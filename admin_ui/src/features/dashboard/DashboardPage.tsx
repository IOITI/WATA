import { useQuery } from '@tanstack/react-query'
import {
  cn,
  formatDay,
  formatMoney,
  formatNumber,
  formatPercent,
  Freshness,
  ItemList,
  KpiGrid,
  KpiTile,
  LiveList,
  LiveListItem,
  Meter,
  PageHeader,
  Panel,
  QueryState,
  SignedValue,
  Skeleton,
  Sparkline,
  StatusBadge,
  TextLink,
  useNow,
  Views,
  WorldClock,
} from 'ioiti-ui'
import { useMemo } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { PositionCard } from '@/features/positions/PositionCard'
import { ServiceActions } from '@/features/system/ServiceActions'
import { inTrouble, worstFirst } from '@/features/system/serviceTrouble'
import { api } from '@/lib/api'
import { actionLabel } from '@/lib/labels'
import { plural } from '@/lib/plural'
import { asPagesWrite } from '@/lib/sentence'
import type { Overview, Position } from '@/lib/types'

import { entryBlockers, openDirections, smallerOrder, upcomingNews } from './entryState'
import { cityOfZone, marketClock, NEW_YORK } from './marketClock'
import { PauseControl } from './PauseControl'
import { TodayPanel } from './TodayPanel'

/** How often the day is read again: what QueryState and Freshness count the answers by. */
const EVERY_MS = 5_000

/** The day's profit and loss, with the days before it that closed a trade, a bar each: up for a gain, down for a loss. */
function DayProfitTile({ overview }: { overview: Overview }) {
  const before = overview.recent_days.filter((day) => day.day_date !== overview.date).map((day) => day.profit_loss)
  const today = overview.day.profit_loss
  return (
    <KpiTile
      label="Day profit and loss"
      value={<SignedValue value={today} kind="money" className="font-semibold whitespace-nowrap" />}
      hint={plural(overview.day.closed_count, 'closed trade')}
    >
      {before.length > 0 && (
        <Sparkline
          variant="bars"
          label={`Profit and loss of the last ${plural(before.length + 1, 'day')} with a trade, today last`}
          values={[...before, today]}
          format={(value) => formatMoney(value, 'EUR', true)}
          width={Math.min(180, 12 * (before.length + 1))}
          height={28}
        />
      )}
    </KpiTile>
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

/** The day's result against its limit: its closed trades, and with what is held once it is priced. */
function DayPerformanceTile({ overview }: { overview: Overview }) {
  const { performance_percent: performance, if_sold_now_percent: ifSoldNow } = overview.day
  const { profit_target_percent: saved, max_day_loss_percent: maxLoss } = overview.limits
  // What is held is sold by the target the position monitor started with, which its card says too.
  const target = overview.open_positions.find((position) => position.exits)?.exits?.day_target.target_percent ?? saved
  const held = ifSoldNow != null
  const reached = ifSoldNow ?? performance

  // The bar runs from zero to the limit on the side the day is on, and says so under it. It counts what is held, as the
  // position monitor does against the day's target.
  let meter = null
  if (reached >= 0 && target) {
    meter = (
      <Meter
        ratio={reached / target}
        tone="success"
        label={held ? 'The day, were everything sold now, against the target' : 'Day performance against the target'}
        scale={['0%', `target ${formatPercent(target, true)}`]}
      />
    )
  } else if (reached < 0 && maxLoss) {
    meter = (
      <Meter
        ratio={reached / maxLoss}
        tone="danger"
        label={held ? 'The day, were everything sold now, against the maximum loss' : 'Day loss against the maximum loss'}
        scale={['0%', `stop ${formatPercent(maxLoss, true)}`]}
      />
    )
  }

  return (
    <KpiTile
      label="Day performance"
      value={<SignedValue value={performance} kind="percent" className="font-semibold" />}
      hint={
        held ? (
          <>
            If sold now <SignedValue value={ifSoldNow} kind="percent" className="font-medium" />
          </>
        ) : (
          'Compounded over the closed trades'
        )
      }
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
      hint={blocked ? 'An entry signal is refused now:' : said}
    >
      {/* Every reason, not the first one only: lifting one must not look like it opens entries. It goes as it is lifted. */}
      <ItemList className="space-y-0.5 text-xs text-muted-foreground">
        {blockers.map((blocker) => (
          <li key={blocker.code}>{blocker.reason}</li>
        ))}
      </ItemList>
    </KpiTile>
  )
}

/**
 * The services that need a look, each as its health check says it, or why none of them can be told of. Nothing while all
 * is well: the top bar says so.
 */
function ServicesToSee({ className }: { className?: string }) {
  // Same query as the status in the top bar: one request serves both.
  const healthQuery = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: 15_000 })
  const troubled = worstFirst(healthQuery.data?.services.filter(inTrouble) ?? [])
  const unknown = healthQuery.isError && !healthQuery.data
  if (troubled.length === 0 && !unknown) return null
  return (
    <Panel
      title={unknown ? 'Services' : 'Services that need a look'}
      action={
        <TextLink variant="quiet" href="/system">
          System
        </TextLink>
      }
      className={className}
      bodyClassName="pt-2"
    >
      <QueryState query={healthQuery}>
        <LiveList aria-label="Services that need a look">
          {troubled.map((service) => (
            <LiveListItem key={service.id} className="space-y-2">
              <span className="flex items-start justify-between gap-3">
                <span className="min-w-0">
                  <span className="font-medium">{service.name}</span>
                  <span className="block text-muted-foreground">{asPagesWrite(service.detail)}</span>
                </span>
                <StatusBadge status={service.status} />
              </span>
              <span className="flex flex-wrap items-center gap-2">
                <ServiceActions service={service} />
              </span>
            </LiveListItem>
          ))}
        </LiveList>
      </QueryState>
    </Panel>
  )
}

/** What is held, a card each, two side by side where there is room. */
function OpenPositions({ positions, timeZone, now, actionsEnabled }: {
  positions: Position[]
  timeZone: string
  now: number
  actionsEnabled: boolean
}) {
  if (positions.length === 0) {
    return <p className="py-6 text-center text-sm text-muted-foreground">No open position.</p>
  }
  return (
    <LiveList aria-label="Open positions" className={cn(positions.length > 1 && 'xl:grid xl:grid-cols-2 xl:gap-x-10 xl:divide-y-0')}>
      {positions.map((position) => (
        <LiveListItem key={position.position_id} className={cn('py-4 first:pt-2', positions.length > 1 && 'xl:pt-2')}>
          <PositionCard position={position} timeZone={timeZone} now={now} actionsEnabled={actionsEnabled} />
        </LiveListItem>
      ))}
    </LiveList>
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
            {/* On a phone what is held comes first, then the tiles, two by two. */}
            <KpiGrid className={cn(overview.open_positions.length > 0 && 'max-sm:order-1')}>
              <DayProfitTile overview={overview} />
              <DayPerformanceTile overview={overview} />
              <TradesTile overview={overview} />
              <NextEntryTile overview={overview} now={now} />
            </KpiGrid>

            <Panel
              bar
              title="Open positions"
              description={overview.open_positions.length > 0 ? 'What each makes at the last bid the position monitor saw, and where WATA sells it.' : undefined}
              action={
                <TextLink variant="quiet" href="/positions">
                  All positions
                </TextLink>
              }
              bodyClassName="pt-2"
            >
              {/* The first position takes the place of the words that there is none, and the words the last one's. */}
              <Views value={overview.open_positions.length > 0 ? 'some' : 'none'}>
                <OpenPositions positions={overview.open_positions} timeZone={timezone} now={now} actionsEnabled={actionsEnabled} />
              </Views>
            </Panel>

            <ServicesToSee className="max-sm:order-2" />
            <TodayPanel overview={overview} className="max-sm:order-2" />
            <MarketClocks timeZone={timezone} now={now} className="max-sm:order-3 sm:hidden" />
          </>
        )}
      </QueryState>
    </>
  )
}
