import { useQuery } from '@tanstack/react-query'
import { Badge, formatDateTime, Hint, LiveList, LiveListItem, Panel, QueryState, ShowMore, SignedValue, Skeleton, TextLink, useNow } from 'ioiti-ui'
import { useId, useState } from 'react'
import type { ReactNode } from 'react'

import { ActionBadge } from '@/components/status'
import { dayHref, dayOffLine, nextDayOff } from '@/features/market/marketCalendarModel'
import { MARKET_CALENDAR_QUERY } from '@/features/market/marketCalendarQuery'
import { todayLine } from '@/features/marketDays/marketDays'
import { MARKET_DAYS_TODAY_QUERY } from '@/features/marketDays/marketDaysQuery'
import { isSignalUuid, signalLink } from '@/features/positions/orderLife'
import { timeOfDay } from '@/features/positions/exits'
import { PositionPeekLink } from '@/features/positions/PositionPeek'
import { isValueOld } from '@/features/positions/unrealised'
import { WAITING } from '@/features/signals/signalTrace'
import { api } from '@/lib/api'
import type { Overview } from '@/lib/types'

import { countedSignals, todaySignals } from './today'
import type { TodaySignal } from './today'

/** How often the day's signals are read again: what QueryState counts the answers by. */
const EVERY_MS = 5_000
/** How many are listed before the others are asked for. */
const LISTED = 8

/** The next day the US market closes, or closes early, leading to its line of the Market calendar. */
function NextDayOff() {
  const calendar = useQuery(MARKET_CALENDAR_QUERY).data
  if (!calendar) return null
  const next = nextDayOff(calendar)
  return (
    <p>
      Next day off:{' '}
      <TextLink href={next ? dayHref(next.day) : '/market-calendar'}>
        {next ? dayOffLine(next, calendar.today) : 'none known ahead'}
      </TextLink>
    </p>
  )
}

/**
 * What today's session of the index looks like so far, or the type of its window that is over, leading to its panel
 * of Market days. It describes: no rule reads it. Nothing on a day without a session, before it starts, or while it
 * cannot be read.
 */
function TodaySession() {
  const today = useQuery(MARKET_DAYS_TODAY_QUERY).data
  const line = today ? todayLine(today) : null
  if (!line) return null
  const link = (
    <TextLink href={line.href}>
      {line.text}
    </TextLink>
  )
  return (
    <p>
      Session: {line.hint ? <Hint content={`${line.hint} It decides nothing: no rule reads it.`}>{link}</Hint> : link}
    </p>
  )
}

/** The trade a signal gave: held still, or what it made. */
function Trade({ signal, now }: { signal: TodaySignal; now: number }) {
  const { trade, tradeId } = signal
  if (!tradeId) return null
  const open = trade?.position_status === 'Open'
  let said: ReactNode = 'its trade'
  if (trade) {
    said = open ? (
      <>
        held, <SignedValue value={trade.live_performance_percent ?? null} kind="percent" stale={isValueOld(trade, now) || undefined} />
      </>
    ) : (
      <>
        <SignedValue value={trade.position_total_performance_percent} kind="percent" />{' '}
        <SignedValue value={trade.position_profit_loss} kind="money" currency={trade.instrument_currency} />
      </>
    )
  }
  return (
    <PositionPeekLink id={tradeId} aria-label={`Position ${tradeId}`}>
      {said}
    </PositionPeekLink>
  )
}

/** When it came, to the minute, leading to the signal's own page, which has its seconds, once the trader has decided. */
function When({ signal, timeZone }: { signal: TodaySignal; timeZone: string }) {
  if (!signal.at) return null
  const at = Date.parse(signal.at)
  const time = timeOfDay(at, timeZone, at)
  if (signal.fate === WAITING || !isSignalUuid(signal.id)) return time
  return (
    <TextLink href={signalLink(signal.id)} aria-label={`The signal of ${formatDateTime(signal.at, timeZone)}`}>
      {time}
    </TextLink>
  )
}

function Signals({ signals, timeZone }: { signals: TodaySignal[]; timeZone: string }) {
  const id = useId()
  const now = useNow(15_000)
  const [all, setAll] = useState(false)
  const shown = all ? signals : signals.slice(0, LISTED)
  return (
    <>
      <LiveList id={id} aria-label="Today’s signals">
        {shown.map((signal) => (
          // On a phone the reason is under the rest, which fits on one line.
          <LiveListItem
            key={signal.id}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 sm:grid sm:grid-cols-[3rem_4rem_8.5rem_minmax(0,1fr)_auto]"
          >
            <span className="tabular-nums text-muted-foreground">
              <When signal={signal} timeZone={timeZone} />
            </span>
            <span>
              <ActionBadge action={signal.action} />
            </span>
            <span>
              <Badge tone={signal.fate.tone}>{signal.fate.label}</Badge>
            </span>
            <span className="text-muted-foreground max-sm:order-last max-sm:basis-full max-sm:empty:hidden">{signal.reason}</span>
            <span className="ml-auto tabular-nums">
              <Trade signal={signal} now={now} />
            </span>
          </LiveListItem>
        ))}
      </LiveList>
      <ShowMore className="pt-2" shown={shown.length} total={signals.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={all ? () => setAll(false) : undefined}>
        {all ? `All ${signals.length} signals.` : `The newest ${shown.length} of ${signals.length} signals.`}
      </ShowMore>
    </>
  )
}

/**
 * The day so far: what its session looks like, the next day off, and each signal with what WATA did with it, why, and the
 * trade it gave.
 */
export function TodayPanel({ overview, className }: { overview: Overview; className?: string }) {
  const { date, timezone } = overview
  const day = { from: date, to: date }
  const journalQuery = useQuery({ queryKey: ['journal', day], queryFn: () => api.journal(day), refetchInterval: EVERY_MS })
  const signalsQuery = useQuery({ queryKey: ['signals'], queryFn: api.signals, refetchInterval: EVERY_MS })
  const closedQuery = useQuery({
    queryKey: ['positions', { status: 'closed', ...day }],
    queryFn: () => api.positions({ status: 'closed', ...day }),
    refetchInterval: EVERY_MS,
  })
  const signals = todaySignals({
    journal: journalQuery.data?.items ?? [],
    received: signalsQuery.data?.items ?? [],
    positions: [...overview.open_positions, ...(closedQuery.data?.items ?? [])],
    date,
    timeZone: timezone,
  })
  return (
    <Panel
      title="Today"
      description={journalQuery.data && signals.length > 0 ? countedSignals(signals) : undefined}
      action={
        <TextLink variant="quiet" href="/signals">
          All signals
        </TextLink>
      }
      className={className}
    >
      <div className="space-y-1 text-sm text-muted-foreground empty:hidden">
        <TodaySession />
        <NextDayOff />
      </div>
      <div className="mt-3">
        <QueryState
          query={journalQuery}
          every={EVERY_MS}
          skeleton={<Skeleton className="h-20 w-full" />}
          isEmpty={() => signals.length === 0}
          empty={<p className="py-4 text-sm text-muted-foreground">No signal today.</p>}
        >
          <Signals signals={signals} timeZone={timezone} />
        </QueryState>
      </div>
    </Panel>
  )
}
