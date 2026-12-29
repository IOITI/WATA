// Analysis › Recurring failures: what the notes on the sessions of the index say of a strategy, cause by cause
// (internal/admin/causes). How many sessions somebody looked at comes first: a cause is only as sure as that. A day that
// failed once is not corrected; what comes back, over weeks, is worth a test (its own page, CausePage.tsx).

import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  ButtonLink,
  Combobox,
  DateRangeFilter,
  Disclosure,
  EmptyState,
  Field,
  FilterBar,
  formatDay,
  Hint,
  KpiGrid,
  KpiTile,
  Meter,
  PageHeader,
  Panel,
  param,
  QueryState,
  rangeParams,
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
import { useAddressParam, useAddressRange } from 'ioiti-ui/react-router'
import { ClipboardPen, NotebookPen } from 'lucide-react'
import { useId, useState } from 'react'

import { NotFoundState } from '@/components/NotFoundState'
import { useAgentState } from '@/features/agent/useConversation'
import { dayCausesQuery } from '@/features/marketDays/marketDaysQuery'
import { isNotFound } from '@/lib/api'
import type { CauseRow, CausesHead, DayCauses } from '@/lib/types'

import {
  askedOf,
  CAUSE_NOT_FOUND,
  causePath,
  CAUSES,
  counted,
  coverageSentence,
  dayPath,
  leftOutSentences,
  measuredSentence,
  namesFailure,
  partsOf,
  recurringSaid,
  sinceSaid,
  sinceSentence,
  strategyName,
  strategyPath,
  strategySaid,
} from './failures'
import { noteTaskPath } from './noteTask'

const TEXT = param.text()
const DAYS_SHOWN = 12

const ratio = (some: number, of: number) => (of > 0 ? some / of : 0)

/** What the counts leave out, a line each. */
export function LeftOut({ head }: { head: CausesHead }) {
  const said = leftOutSentences(head)
  if (said.length === 0) return null
  return (
    <Alert tone={head.unread ? 'warning' : 'neutral'}>
      <AlertDescription>
        <ul className="space-y-1">
          {said.map((sentence) => (
            <li key={sentence}>{sentence}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}

/** The losing sessions nobody noted, and the research task that would note them. */
function Unnoted({ data }: { data: DayCauses }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const agent = useAgentState()
  const days = data.coverage.losing_without
  const strategy = data.strategy
  if (days.length === 0 || !strategy) return null
  const shown = all ? days : days.slice(0, DAYS_SHOWN)
  return (
    <div className="mt-5 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">Losing sessions nobody noted</p>
        {agent.data?.enabled && (
          <Hint content="Opens a research task filled in: these sessions first, no backtest, the budget you set. Nothing starts before you start it.">
            <ButtonLink href={noteTaskPath(strategy.strategy)} size="sm" variant="outline" leftIcon={<ClipboardPen aria-hidden className="size-3.5" />}>
              Have them noted
            </ButtonLink>
          </Hint>
        )}
      </div>
      <ul id={id} className="flex flex-wrap gap-x-3 gap-y-1.5 text-sm" aria-label="Losing sessions nobody noted">
        {shown.map((day) => (
          <li key={day}>
            <TextLink href={dayPath(day)}>{formatDay(day)}</TextLink>
          </li>
        ))}
      </ul>
      {days.length > DAYS_SHOWN && (
        <ShowMore shown={shown.length} total={days.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
      )}
    </div>
  )
}

function Coverage({ data }: { data: DayCauses }) {
  const { coverage } = data
  const recurring = data.rows.filter((row) => row.recurring).length
  return (
    <Panel bar title="What the counts rest on" description={coverageSentence(coverage)}>
      <KpiGrid>
        <KpiTile label="Losing sessions with a note" value={counted({ with: coverage.losing_noted, of: coverage.losing })}>
          <Meter ratio={ratio(coverage.losing_noted, coverage.losing)} label="Losing sessions with a note" />
        </KpiTile>
        <KpiTile label="Winning sessions with a note" value={counted({ with: coverage.winning_noted, of: coverage.winning })}>
          <Meter ratio={ratio(coverage.winning_noted, coverage.winning)} label="Winning sessions with a note" />
        </KpiTile>
        <KpiTile
          label="Sessions with a result"
          value={coverage.sessions}
          hint={coverage.untraded > 0 ? `${coverage.untraded} without a trade` : data.first && data.last ? `${formatDay(data.first)} to ${formatDay(data.last)}` : undefined}
        />
        <KpiTile label="Causes that recur" value={recurring} hint={`${data.means.recurring.sessions} sessions or more, in ${data.means.recurring.weeks} weeks or more`} />
      </KpiGrid>
      <Unnoted data={data} />
    </Panel>
  )
}

function CauseTable({ rows, data, period }: { rows: readonly CauseRow[]; data: DayCauses; period: string | null }) {
  return (
    <Table aria-label="The causes noted">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Cause</TableHeaderCell>
          <TableHeaderCell>Does it come back?</TableHeaderCell>
          <TableHeaderCell numeric>Noted on</TableHeaderCell>
          <TableHeaderCell numeric>Of the losing ones</TableHeaderCell>
          <TableHeaderCell numeric>They made</TableHeaderCell>
          <TableHeaderCell>Since the last change</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map((row) => {
          const said = recurringSaid(row, data.means)
          return (
            <TableRow key={row.cause}>
              <TableCell>
                <TextLink href={causePath(row.cause, { strategy: data.strategy?.strategy, period })} className="font-medium" data-page-name="">
                  {CAUSES[row.cause].label}
                </TextLink>
                <span className="block min-w-48 text-xs text-muted-foreground">{CAUSES[row.cause].said}</span>
              </TableCell>
              <TableCell>
                <Hint content={said.why}>
                  <Badge tone={said.tone}>{said.label}</Badge>
                </Hint>
              </TableCell>
              <TableCell numeric className="whitespace-nowrap">
                {counted({ with: row.sessions, of: row.noted })}
                <span className="block text-xs text-muted-foreground">{row.weeks} week{row.weeks === 1 ? '' : 's'}</span>
              </TableCell>
              <TableCell numeric className="whitespace-nowrap">{counted({ with: row.losing, of: row.losing_noted })}</TableCell>
              <TableCell numeric className="whitespace-nowrap">
                <SignedValue value={row.percent} kind="percent" />
                {row.worst_day && (
                  <span className="block text-xs text-muted-foreground">
                    <TextLink href={dayPath(row.worst_day)} aria-label={`The worst, ${formatDay(row.worst_day)}`}>worst</TextLink>{' '}
                    <SignedValue value={row.worst} kind="percent" />
                  </span>
                )}
              </TableCell>
              <TableCell>
                {row.since ? (
                  <Hint content={sinceSentence(row.since)}>
                    <span className="flex flex-wrap items-center gap-1.5">
                      {namesFailure(row.cause) && <Badge tone={sinceSaid(row.since).tone}>{sinceSaid(row.since).label}</Badge>}
                      <span className="text-xs tabular-nums text-muted-foreground">{counted(row.since.after)}</span>
                    </span>
                  </Hint>
                ) : (
                  <span className="text-muted-foreground">Nothing changed</span>
                )}
              </TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}

function Rows({ data, period }: { data: DayCauses; period: string | null }) {
  const { noted, measured, neither } = partsOf(data.rows)
  const strategy = data.strategy?.strategy
  return (
    <>
      <Panel
        bar
        density="compact"
        title="The causes noted"
        description="Each count is out of the sessions somebody noted. A session with several causes counts for each: never add two rows."
      >
        {noted.length === 0 ? (
          <EmptyState
            density="compact"
            icon={<NotebookPen />}
            title="No session of it has a note that counts"
            description="A note is written once a session is over: by you on its panel in Market days, by Claude, or by the daily debrief once it is switched on. It counts for the strategy it says it is about."
            actions={<ButtonLink href="/market-days" size="sm" variant="outline">Market days</ButtonLink>}
          />
        ) : (
          <CauseTable rows={noted} data={data} period={period} />
        )}
      </Panel>
      {measured.length > 0 && (
        <Panel density="compact" title="Seen in the figures, noted by nobody" description="Sessions that meet what measures a cause, though no note names it. A measure explains nothing by itself: look at the days.">
          <ul className="space-y-2 text-sm">
            {measured.map((row) => (
              <li key={row.cause}>
                <TextLink href={causePath(row.cause, { strategy, period })} className="font-medium">{CAUSES[row.cause].label}</TextLink>
                <span className="block text-muted-foreground">{measuredSentence(row.measured)}</span>
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {neither.length > 0 && (
        <Disclosure summary={`${neither.length} causes with nothing to show`}>
          <ul className="flex flex-wrap gap-x-3 gap-y-1.5 pt-2 text-sm">
            {neither.map((row) => (
              <li key={row.cause}>
                <Hint content={CAUSES[row.cause].said}>
                  <TextLink href={causePath(row.cause, { strategy, period })}>{CAUSES[row.cause].label}</TextLink>
                </Hint>
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </>
  )
}

export function RecurringFailuresPage() {
  const [strategy, setStrategy] = useAddressParam('strategy', TEXT)
  const [range, setRange] = useAddressRange('period', { default: 'all' })
  const [period] = useAddressParam('period', TEXT)
  const id = useId()
  const query = useQuery(dayCausesQuery(askedOf(strategy, rangeParams(range))))
  if (isNotFound(query.error)) return <NotFoundState {...CAUSE_NOT_FOUND} />
  const data = query.data
  const shown = data?.strategy ?? null
  const path = strategyPath(shown?.strategy)
  return (
    <>
      <PageHeader
        title="Recurring failures"
        description="Why the sessions of a strategy failed, as noted once each was over, and what comes back. A failure seen once is not one to correct."
      />
      <FilterBar align="end" end={<DateRangeFilter value={range} onChange={setRange} />}>
        <Field label="Strategy" htmlFor={id} className="w-full sm:w-96">
          <Combobox
            id={id}
            className="w-full"
            value={shown?.strategy ?? null}
            onChange={(value) => setStrategy(value ?? '')}
            placeholder="No strategy with a result yet"
            options={(data?.strategies ?? []).map((one) => ({ value: one.strategy, label: strategyName(one), description: strategySaid(one) }))}
          />
        </Field>
      </FilterBar>
      <QueryState query={query}>
        {(found) =>
          found.strategy === null ? (
            <EmptyState
              icon={<NotebookPen />}
              title="Nothing has a result yet"
              description="A signal rule, or a finished backtest, gives its sessions a result. Notes on them are then counted here."
              actions={<ButtonLink href="/backtests" size="sm" variant="outline">Backtests</ButtonLink>}
            />
          ) : (
            <>
              <p className="text-sm text-muted-foreground">
                {strategySaid(found.strategy)}
                {found.strategy.kind === 'rule' ? ': its real trades on the sessions it was live, its days on paper before.' : '.'}
                {found.linked && <> Beside them, the backtest linked to it: <TextLink href={strategyPath(found.linked.strategy) ?? '/backtests'}>{strategyName(found.linked)}</TextLink>.</>}
                {path && <> <TextLink href={path}>Open it</TextLink></>}
              </p>
              <LeftOut head={found} />
              <Coverage data={found} />
              <Rows data={found} period={period || null} />
            </>
          )}
      </QueryState>
    </>
  )
}
