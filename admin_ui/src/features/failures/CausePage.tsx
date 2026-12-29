// Analysis › Recurring failures › a cause: the sessions of a strategy it was noted on, one by one and week by week, what
// kind of sessions they were, how often it was noted before and after each change, the tests that fit it and what was
// tried against it already (GET /api/market-days/causes/<cause>). From here an experiment is opened, a hypothesis filed
// for the research autopilot, or the AI agent asked: nothing on this page corrects anything by itself.

import { useQuery } from '@tanstack/react-query'
import {
  Badge,
  Button,
  ButtonLink,
  cn,
  Columns,
  DateRangeFilter,
  EmptyState,
  FilterBar,
  formatDateTime,
  formatDay,
  formatPercent,
  Hint,
  InteractiveTimeline,
  KpiGrid,
  KpiTile,
  PageHeader,
  Panel,
  param,
  QueryState,
  rangeParams,
  SegmentedControl,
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
import { FlaskConical, ListPlus, StickyNote } from 'lucide-react'
import { useId, useMemo, useState } from 'react'
import { useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { HypothesisDialog } from '@/features/agent/HypothesisDialog'
import { useSession } from '@/features/auth/auth-context'
import { VERDICT } from '@/features/backtests/experiments'
import { RunPeekLink } from '@/features/backtests/RunPeek'
import { NoteItem } from '@/features/marketDays/DayNotes'
import { shapeLabel, SHAPE_LABELS, SHAPES, SIZE_LABELS, SIZES } from '@/features/marketDays/marketDays'
import { dayCauseQuery } from '@/features/marketDays/marketDaysQuery'
import { isNotFound } from '@/lib/api'
import type { CauseCount, CauseDay, CauseSession, DayCauseWhole, DayStrategy } from '@/lib/types'

import { ExperimentDialog } from './ExperimentDialog'
import {
  answeredNotes,
  askedOf,
  CAUSE_NOT_FOUND,
  CAUSES,
  changeItems,
  counted,
  dayMark,
  type DayMark,
  dayMarkSaid,
  dayPath,
  experimentDraft,
  failuresPath,
  isCause,
  leftOutSaid,
  MARKS,
  measuredSentence,
  motivatingDays,
  namesFailure,
  queueDraft,
  recurringSaid,
  settingPath,
  sinceSaid,
  sourceOf,
  strategyName,
  strategyPath,
  strategySaid,
  testStart,
  weeksOf,
} from './failures'
import { LeftOut } from './RecurringFailuresPage'

const TEXT = param.text()
const VIEW = param.oneOf(['list', 'calendar'] as const, 'list')
const SESSIONS_SHOWN = 10
const WEEKS_SHOWN = 13
const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri']

/** A session the cause was noted on, or that only meets what measures it. */
function SessionItem({ session, strategy }: { session: CauseSession; strategy: DayStrategy | null }) {
  const source = sourceOf(session, strategy)
  const answered = answeredNotes(session.notes)
  const kind = [session.shape && shapeLabel(session.shape, null), session.size && SIZE_LABELS[session.size].toLowerCase()].filter(Boolean).join(', ')
  return (
    <li className="space-y-3 py-4 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm">
        <TextLink href={dayPath(session.day)} className="font-medium">{`${session.weekday} ${formatDay(session.day)}`}</TextLink>
        <span>
          <SignedValue value={session.percent} kind="percent" />
          <span className="text-muted-foreground"> in {session.trades} trade{session.trades === 1 ? '' : 's'}</span>
        </span>
        <span className="text-muted-foreground">
          {source.href ? <TextLink href={source.href}>{source.label}</TextLink> : source.label}
        </span>
        {session.linked && (
          <span className="text-muted-foreground">
            its backtest: <SignedValue value={session.linked.percent} kind="percent" />
          </span>
        )}
        {kind && <span className="text-muted-foreground">{kind}</span>}
        {session.release && <Badge tone="neutral" variant="outline">US release</Badge>}
        {!session.noted && <Badge tone="neutral" variant="outline">Measured, not noted for it</Badge>}
        {session.stale && (
          <Hint content="Made with older backtest code">
            <Badge tone="neutral" variant="outline">Older code</Badge>
          </Hint>
        )}
        {session.partial && (
          <Hint content="Recorded for less than its trading hours">
            <Badge tone="neutral" variant="outline">Partly recorded</Badge>
          </Hint>
        )}
      </div>
      {session.notes.length > 0 && (
        <ul className="space-y-3 border-l-2 border-border pl-4">
          {session.notes.map((note) => (
            <li key={note.id}>
              <NoteItem note={note} answered={answered.has(note.id)} />
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}

function SessionList({ found }: { found: DayCauseWhole }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const shown = all ? found.sessions : found.sessions.slice(0, SESSIONS_SHOWN)
  if (found.sessions.length === 0) {
    return <EmptyState density="compact" title="No session here" description="Nobody noted it for this strategy, and no session meets what measures it." />
  }
  return (
    <>
      <ul id={id} className="divide-y divide-border/60">
        {shown.map((session) => (
          <SessionItem key={session.day} session={session} strategy={found.strategy} />
        ))}
      </ul>
      {found.sessions.length > SESSIONS_SHOWN && (
        <ShowMore className="mt-4" shown={shown.length} total={found.sessions.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
      )}
    </>
  )
}

const MARK_CELL: Record<DayMark, string> = {
  noted: 'bg-foreground/15 text-foreground',
  measured: 'border border-dashed border-foreground/60',
  looked: 'border border-border',
  none: 'border border-transparent text-muted-foreground',
}

function DayBox({ day }: { day: CauseDay }) {
  const mark = dayMark(day)
  const said = dayMarkSaid(day)
  return (
    <Hint content={said}>
      <TextLink
        href={dayPath(day.day)}
        aria-label={said}
        className={cn('flex min-w-14 items-center justify-between gap-1 rounded-md px-1.5 py-1 text-xs tabular-nums no-underline hover:underline', MARK_CELL[mark])}
      >
        <span>{day.trades === 0 ? '–' : formatPercent(day.percent, true)}</span>
        {mark === 'noted' && <StickyNote aria-hidden className="size-3 shrink-0" />}
      </TextLink>
    </Hint>
  )
}

/** Every session of the strategy, a week a line: how close together the noted ones are. */
function SessionCalendar({ calendar }: { calendar: readonly CauseDay[] }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const weeks = useMemo(() => weeksOf(calendar), [calendar])
  const shown = all ? weeks : weeks.slice(0, WEEKS_SHOWN)
  return (
    <div className="space-y-3">
      <div id={id}>
        <Table aria-label="Its sessions, week by week" density="dense">
          <TableHead>
            <TableRow>
              <TableHeaderCell>Week of</TableHeaderCell>
              {WEEKDAYS.map((weekday) => (
                <TableHeaderCell key={weekday}>{weekday}</TableHeaderCell>
              ))}
            </TableRow>
          </TableHead>
          <TableBody>
            {shown.map((week) => (
              <TableRow key={week.week}>
                <TableCell className="whitespace-nowrap text-muted-foreground">{formatDay(week.week)}</TableCell>
                {week.days.map((day, place) => (
                  <TableCell key={WEEKDAYS[place]}>{day && <DayBox day={day} />}</TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {weeks.length > WEEKS_SHOWN && (
        <ShowMore shown={shown.length} total={weeks.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)}>
          {all ? `All ${weeks.length} weeks.` : `The newest ${WEEKS_SHOWN} of ${weeks.length} weeks.`}
        </ShowMore>
      )}
      <ul className="flex flex-wrap gap-x-4 gap-y-1.5 text-xs text-muted-foreground" aria-label="What the marks mean">
        {(Object.keys(MARKS) as DayMark[]).map((mark) => (
          <li key={mark} className="flex items-center gap-1.5">
            <span aria-hidden className={cn('inline-flex h-4 w-7 items-center justify-center rounded-sm', MARK_CELL[mark])}>
              {mark === 'noted' ? <StickyNote className="size-2.5" /> : mark === 'none' ? '–' : null}
            </span>
            {MARKS[mark]}
          </li>
        ))}
      </ul>
    </div>
  )
}

function Kinds({ label, rows }: { label: string; rows: readonly { name: string; count: CauseCount }[] }) {
  return (
    <Table aria-label={`Noted, by ${label.toLowerCase()}`} density="tight">
      <TableHead>
        <TableRow>
          <TableHeaderCell>{label}</TableHeaderCell>
          <TableHeaderCell numeric>Noted for it</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map((row) => (
          <TableRow key={row.name}>
            <TableCell>{row.name}</TableCell>
            <TableCell numeric className={cn(row.count.of === 0 && 'text-muted-foreground')}>{counted(row.count)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Tests({ found }: { found: DayCauseWhole }) {
  if (found.tests.length === 0) {
    return <p className="text-sm text-muted-foreground">It names no failure, so nothing is to be tested against it.</p>
  }
  return (
    <ul className="divide-y divide-border/60">
      {found.tests.map((test) => {
        const start = testStart(test, found)
        const setting = settingPath(test.id)
        return (
          <li key={test.id} className="flex flex-col gap-2 py-3 text-sm first:pt-0 last:pb-0 sm:flex-row sm:items-start sm:justify-between">
            <div className="min-w-0">
              <p className="font-medium">{test.name}</p>
              <p className="text-muted-foreground">{test.said}</p>
              {setting && <p className="text-xs"><TextLink href={setting}>Where it is set for real</TextLink></p>}
            </div>
            {'href' in start ? (
              <ButtonLink href={start.href} size="sm" variant="outline" className="shrink-0">{start.label}</ButtonLink>
            ) : (
              <span className="text-xs text-muted-foreground sm:max-w-56 sm:text-right">{start.why}</span>
            )}
          </li>
        )
      })}
    </ul>
  )
}

function Tried({ found, timezone }: { found: DayCauseWhole; timezone: string }) {
  if (found.experiments.length === 0) {
    return <p className="text-sm text-muted-foreground">No experiment names this cause for this strategy.</p>
  }
  return (
    <Table aria-label="The experiments on it" density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Experiment</TableHeaderCell>
          <TableHeaderCell>Conclusion</TableHeaderCell>
          <TableHeaderCell numeric>Tries</TableHeaderCell>
          <TableHeaderCell>Candidate</TableHeaderCell>
          <TableHeaderCell numeric>Noted since</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {found.experiments.map((experiment) => {
          const said = experiment.verdict ? VERDICT[experiment.verdict] : null
          return (
            <TableRow key={experiment.id}>
              <TableCell>
                <TextLink href="/backtests/experiments">{experiment.title}</TextLink>
                <span className="block text-xs text-muted-foreground">
                  <span className="font-mono">{experiment.family}</span>, opened {formatDateTime(experiment.opened_at, timezone, false)}
                </span>
              </TableCell>
              <TableCell>{said ? <Badge tone={said.tone}>{said.label}</Badge> : <span className="text-muted-foreground">Open</span>}</TableCell>
              <TableCell numeric>
                {experiment.trials > 0 ? <TextLink href={`/backtests?experiment=${encodeURIComponent(experiment.id)}`}>{experiment.trials}</TextLink> : 0}
              </TableCell>
              <TableCell>
                {experiment.candidate ? (
                  <RunPeekLink id={experiment.candidate} className="font-mono text-xs underline underline-offset-2">{experiment.candidate}</RunPeekLink>
                ) : '—'}
              </TableCell>
              <TableCell numeric>{experiment.noted_since ? counted(experiment.noted_since) : '—'}</TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}

function Whole({ found }: { found: DayCauseWhole }) {
  const { timezone } = useSession()
  const [view, setView] = useAddressParam('view', VIEW)
  const { row } = found
  const recurring = recurringSaid(row, found.means)
  const noted = {
    label: 'Noted on',
    value: `${counted({ with: row.sessions, of: row.noted })} sessions`,
    hint: row.sessions > 0 ? `${row.weeks} week${row.weeks === 1 ? '' : 's'}, the last on ${formatDay(row.last ?? '')}` : 'Of those somebody noted',
  }
  const changes = useMemo(() => changeItems(found.changes, timezone, found.cause), [found.changes, found.cause, timezone])
  return (
    <>
      <LeftOut head={found} />
      <KpiGrid>
        {row.recurring ? <KpiTile {...noted} tone="warning" toneLabel={recurring.label} /> : <KpiTile {...noted} />}
        <KpiTile label="Of the losing sessions noted" value={counted({ with: row.losing, of: row.losing_noted })} hint={`${found.coverage.losing_noted} of ${found.coverage.losing} losing ones have a note`} />
        <KpiTile
          label="Its sessions made"
          value={<SignedValue value={row.percent} kind="percent" />}
          hint={row.worst_day ? <>The worst, {formatDay(row.worst_day)}: <SignedValue value={row.worst} kind="percent" /></> : undefined}
        />
        <KpiTile
          label="Since the last change"
          value={row.since ? counted(row.since.after) : '—'}
          hint={row.since ? `${namesFailure(found.cause) ? `${sinceSaid(row.since).label}. ` : ''}${counted(row.since.before)} before it` : 'Nothing it runs changed in these days'}
        />
      </KpiGrid>
      <p className="text-sm text-muted-foreground">
        {recurring.why} {measuredSentence(row.measured)}
      </p>
      <Panel
        bar
        title="Its sessions"
        description="Those somebody noted for it, and those that only meet what measures it. The newest first."
        action={
          <SegmentedControl label="How its sessions are shown" size="sm" value={view} onChange={setView}
            options={[{ value: 'list', label: 'One by one' }, { value: 'calendar', label: 'By week' }]} />
        }
      >
        {view === 'calendar' ? <SessionCalendar calendar={found.calendar} /> : <SessionList found={found} />}
      </Panel>
      <Panel title="What kind of sessions" description="Out of the sessions of that kind somebody noted. A type is known after the close: it explains, and it chooses nothing.">
        <Columns>
          <Kinds label="Shape" rows={SHAPES.map((shape) => ({ name: SHAPE_LABELS[shape], count: found.kinds.shape[shape] }))} />
          <Kinds label="Size" rows={SIZES.map((size) => ({ name: SIZE_LABELS[size], count: found.kinds.size[size] }))} />
        </Columns>
      </Panel>
      <Panel title="Before and after each change" description={`What it runs and the settings it trades with, as they changed. Under ${found.means.since} noted sessions since, it is too early to say.`}>
        {changes.length === 0 ? (
          <p className="text-sm text-muted-foreground">Nothing it runs changed in these days.</p>
        ) : (
          <InteractiveTimeline key={changes.map((item) => item.id).join('|')} items={changes} label="What changed" defaultExpandedIds={changes.map((item) => item.id)} className="max-w-[60rem]" />
        )}
      </Panel>
      <Panel title="Tests that fit it" description="Each is tried in an experiment, on days the idea did not come from.">
        <Tests found={found} />
      </Panel>
      <Panel title="What was tried" description="The experiments that name it, and how often it was noted once each was concluded.">
        <Tried found={found} timezone={timezone} />
      </Panel>
    </>
  )
}

export function CausePage() {
  const { cause } = useParams()
  const [strategy] = useAddressParam('strategy', TEXT)
  const [period] = useAddressParam('period', TEXT)
  const [range, setRange] = useAddressRange('period', { default: 'all' })
  const [opening, setOpening] = useState<'experiment' | 'hypothesis' | null>(null)
  const known = isCause(cause)
  const query = useQuery({ ...dayCauseQuery(cause ?? '', askedOf(strategy, rangeParams(range))), enabled: known })
  if (!known || isNotFound(query.error)) return <NotFoundState {...CAUSE_NOT_FOUND} />
  const found = query.data?.cause === cause ? query.data : undefined
  const of = found?.strategy ?? null
  const failure = namesFailure(cause)
  const subject = of ? { kind: 'cause' as const, id: `${of.strategy}/${cause}`, label: `${CAUSES[cause].label}, ${strategyName(of)}` } : null
  return (
    <>
      <PageHeader
        title={CAUSES[cause].label}
        description={CAUSES[cause].said}
        actions={
          found && subject ? (
            <>
              <AskAgentLink subject={subject} />
              {failure && found.row.sessions > 0 && (
                <>
                  <Button size="sm" variant="outline" leftIcon={<ListPlus aria-hidden className="size-3.5" />} onClick={() => setOpening('hypothesis')}>
                    Add to the research queue
                  </Button>
                  <Button size="sm" leftIcon={<FlaskConical aria-hidden className="size-3.5" />} onClick={() => setOpening('experiment')}>
                    Open an experiment on it
                  </Button>
                </>
              )}
            </>
          ) : undefined
        }
      />
      <FilterBar end={<DateRangeFilter value={range} onChange={setRange} />}>
        {of && (
          <p className="text-sm">
            <TextLink href={strategyPath(of.strategy) ?? failuresPath()} className="font-medium">{strategyName(of)}</TextLink>
            <span className="text-muted-foreground"> · {strategySaid(of)} · </span>
            <TextLink href={failuresPath({ strategy: of.strategy, period: period || null })}>All its causes</TextLink>
          </p>
        )}
      </FilterBar>
      <QueryState query={query}>{(whole) => <Whole found={whole} />}</QueryState>
      {found && opening === 'experiment' && (
        <ExperimentDialog
          title={`An experiment on “${CAUSES[found.cause].label}”`}
          initial={experimentDraft(found)}
          daysSaid={leftOutSaid(motivatingDays(found.sessions).leftOut)}
          onClose={() => setOpening(null)}
        />
      )}
      {found && opening === 'hypothesis' && (
        <HypothesisDialog initial={queueDraft(found)} daysSaid={leftOutSaid(motivatingDays(found.sessions).leftOut)} onClose={() => setOpening(null)} />
      )}
      {subject && <AgentSheet subject={subject} />}
    </>
  )
}
