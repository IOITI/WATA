// Every day the trader takes no entry, or fewer (GET /api/market-calendar): the US market's holidays and early
// closes, config.json's closed dates and the windows around US releases. The year at a glance, then each day with
// what WATA does then. The releases the macro_news rule does not apply are shown when asked, as details that block
// nothing. Nothing here changes anything: each kind says where it is changed.

import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  cn,
  Fold,
  formatDay,
  Hint,
  KpiGrid,
  KpiTile,
  MultiSelect,
  PageHeader,
  Panel,
  QueryState,
  Switch,
  TabPanel,
  Tabs,
  TextLink,
} from 'ioiti-ui'
import { RouterLink } from 'ioiti-ui/react-router'
import { useMemo } from 'react'
import { useSearchParams } from 'react-router'

import { configKeyHref } from '@/features/config/catalog'
import { plural } from '@/lib/plural'
import { capital } from '@/lib/sentence'
import type { BlockedDay, DayEffect, MarketCalendar } from '@/lib/types'

import {
  blockLabel,
  blockName,
  blockSentence,
  blockTone,
  chosenYear,
  countByEffect,
  dayAnchor,
  dayLabel,
  defaultKinds,
  dayOffWhat,
  daysOfYear,
  EFFECT_LABELS,
  monthsOf,
  nextDayOff,
  nextRelease,
  nextReleaseLine,
  nextWindow,
  relativeLabel,
  releaseView,
  showsReleases,
  todayTile,
  withView,
  yearsOf,
  zonesLine,
} from './marketCalendarModel'
import type { Month, ReleaseView } from './marketCalendarModel'
import { MARKET_CALENDAR_QUERY } from './marketCalendarQuery'

// Told apart by their shape as by their colour: a closed day is filled whole, one that closes early from its middle on, and a
// release window has a line at its foot.
const EFFECT_CELL: Record<DayEffect, string> = {
  closed: 'bg-negative/15 text-negative font-semibold',
  early_close: 'bg-linear-to-r from-transparent from-50% to-warning/25 to-50% text-warning font-semibold',
  window: 'bg-info/10 text-info shadow-[inset_0_-2px_0_0_currentColor]',
  // Blocks nothing: an outline alone, said in words too (the hint, the list, the words for screen readers).
  none: 'border border-dashed border-muted-foreground/70 text-muted-foreground',
}

const WEEK_HEADS = ['M', 'T', 'W', 'T', 'F', 'S', 'S']

function Notices({ calendar }: { calendar: MarketCalendar }) {
  const newsHref = calendar.news.link ? configKeyHref(calendar.news.link) : '/config'
  const closedHref = calendar.closed_dates.link ? configKeyHref(calendar.closed_dates.link) : '/config'
  return (
    <>
      {!calendar.us.readable && (
        <Alert tone="danger">
          <AlertDescription>
            The US market's calendar could not be read ({calendar.us.error ?? 'unknown error'}): its holidays and early closes are not listed.
          </AlertDescription>
        </Alert>
      )}
      {calendar.us.upkeep && (
        <Alert tone="warning">
          <AlertDescription>{calendar.us.upkeep}.</AlertDescription>
        </Alert>
      )}
      {!calendar.news.readable && (
        <Alert tone="danger">
          <AlertDescription>
            The calendar of US releases could not be read ({calendar.news.error ?? 'unknown error'}): no release is listed.
          </AlertDescription>
        </Alert>
      )}
      {calendar.news.rule_error && (
        <Alert tone="danger">
          <AlertDescription>
            The{' '}
            <TextLink href={newsHref}>
              macro_news rule
            </TextLink>{' '}
            in config.json could not be read ({calendar.news.rule_error}): no window is kept around releases.
          </AlertDescription>
        </Alert>
      )}
      {calendar.news.upkeep && (
        <Alert tone="warning">
          <AlertDescription>{calendar.news.upkeep}.</AlertDescription>
        </Alert>
      )}
      {calendar.closed_dates.unreadable.length > 0 && (
        <Alert tone="warning">
          <AlertDescription>
            Not a date: {calendar.closed_dates.unreadable.join(', ')} in config.json's{' '}
            <TextLink href={closedHref}>
              closed dates
            </TextLink>
            .
          </AlertDescription>
        </Alert>
      )}
      {!calendar.news.on && (
        <Alert tone="neutral">
          <AlertDescription>
            No window is kept around US releases: the{' '}
            <TextLink href={newsHref}>
              macro_news rule
            </TextLink>{' '}
            is not in config.json, so FOMC, CPI, NFP and PCE days block nothing. "US releases not applied" shows them
            without changing that.
          </AlertDescription>
        </Alert>
      )}
    </>
  )
}

function Tiles({ calendar, year, days }: { calendar: MarketCalendar; year: number; days: BlockedDay[] }) {
  const next = nextDayOff(calendar)
  const release = nextWindow(calendar)
  const unapplied = release ? null : nextRelease(calendar, defaultKinds(calendar))
  const counts = countByEffect(days)
  const today = todayTile(calendar)
  return (
    <KpiGrid>
      <KpiTile label="Today" value={today.value} hint={today.hint} />
      <KpiTile
        label="Next day off"
        value={next ? dayLabel(next.day, next.day.slice(0, 4) !== calendar.today.slice(0, 4)) : 'None known'}
        hint={next ? capital(dayOffWhat(next)) : `Nothing known after ${calendar.us.until ?? 'the calendar'}`}
      />
      <KpiTile
        label="Next release window"
        value={release ? dayLabel(release.day, release.day.slice(0, 4) !== calendar.today.slice(0, 4)) : calendar.news.on ? 'None known' : 'Off'}
        hint={
          release
            ? blockSentence(release.blocks.find((block) => block.kind === 'release' && block.applies) ?? release.blocks[0], calendar.timezone)
            : calendar.news.on
              ? `Nothing known after ${calendar.news.known_until ?? 'the calendar'}`
              : unapplied
                ? `The macro_news rule is not in config.json. Next: ${nextReleaseLine(unapplied, calendar.today)}`
                : 'The macro_news rule is not in config.json'
        }
      />
      <KpiTile
        label={`In ${year}`}
        value={`${counts.closed} closed`}
        hint={`${plural(counts.early_close, 'early close')}, ${plural(counts.window, 'release window')}`}
      />
    </KpiGrid>
  )
}

function MonthGrid({ month, timeZone, today }: { month: Month; timeZone: string; today: string }) {
  return (
    <table className="w-full table-fixed border-separate border-spacing-0.5 text-center text-xs tabular-nums">
      <caption className="pb-1 text-left text-sm font-medium text-foreground">{month.label}</caption>
      <thead>
        <tr>
          {WEEK_HEADS.map((head, index) => (
            <th key={index} scope="col" className="font-normal text-muted-foreground">
              {head}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {month.weeks.map((week, index) => (
          <tr key={index}>
            {week.map((cell, position) => {
              if (!cell) return <td key={position} />
              const frame = cn(
                'block rounded-sm py-0.5',
                cell.weekend && !cell.blocked && 'text-muted-foreground/50',
                // A day gone by is greyed, a blocked one kept readable: yesterday's holiday is what is looked for.
                cell.past && !cell.today && !cell.blocked && 'opacity-60',
                cell.today && 'ring-1 ring-foreground',
              )
              if (!cell.blocked) {
                return (
                  <td key={position}>
                    <span className={frame}>{cell.date}</span>
                  </td>
                )
              }
              const blocked = cell.blocked
              const said = blocked.blocks.map((block) => `${blockLabel(block)}: ${blockSentence(block, timeZone)}`)
              const relative = relativeLabel(blocked.day, today)
              return (
                <td key={position}>
                  <Hint
                    className="flex w-full"
                    content={
                      <span className="block max-w-xs space-y-1 text-left">
                        <span className="block font-medium">
                          {dayLabel(blocked.day)}
                          {relative && ` (${relative})`}
                        </span>
                        {said.map((line) => (
                          <span key={line} className="block">
                            {line}
                          </span>
                        ))}
                      </span>
                    }
                  >
                    <a href={`#${dayAnchor(blocked.day)}`} className={cn(frame, EFFECT_CELL[blocked.effect], 'grow hover:underline')}>
                      <span aria-hidden>{cell.date}</span>
                      <span className="sr-only">{`${cell.date} ${month.label}: ${EFFECT_LABELS[blocked.effect]}`}</span>
                    </a>
                  </Hint>
                </td>
              )
            })}
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function YearPanel({ calendar, year, days, view }: { calendar: MarketCalendar; year: number; days: BlockedDay[]; view: ReleaseView }) {
  const months = useMemo(() => monthsOf(year, days, calendar.today), [year, days, calendar.today])
  return (
    <Panel bar id="year" title={`${year} at a glance`} description="Each blocked day, marked by what it does, leads to its line below.">
      {/* From their top: one of five weeks is not stretched to the height of one of six. */}
      <div className="grid grid-cols-2 items-start gap-x-4 gap-y-4 sm:gap-x-6 lg:grid-cols-3 xl:grid-cols-4">
        {months.map((month) => (
          <MonthGrid key={month.month} month={month} timeZone={calendar.timezone} today={calendar.today} />
        ))}
      </div>
      <ul className="mt-4 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground" aria-label="Legend">
        {(['closed', 'early_close', 'window'] as DayEffect[]).map((effect) => (
          <li key={effect} className="flex items-center gap-1.5">
            <span className={cn('inline-block size-3 rounded-sm ring-1 ring-current', EFFECT_CELL[effect])} aria-hidden />
            {EFFECT_LABELS[effect]}
          </li>
        ))}
        {view.unapplied && (
          <li className="flex items-center gap-1.5">
            <span className={cn('inline-block size-3 rounded-sm', EFFECT_CELL.none)} aria-hidden />
            {EFFECT_LABELS.none}
          </li>
        )}
        <li className="flex items-center gap-1.5">
          <span className="inline-block size-3 rounded-sm ring-1 ring-foreground" aria-hidden />
          Today
        </li>
      </ul>
    </Panel>
  )
}

function DaysPanel({ calendar, days }: { calendar: MarketCalendar; days: BlockedDay[] }) {
  const closedHref = calendar.closed_dates.link ? configKeyHref(calendar.closed_dates.link) : '/config'
  return (
    <Panel id="days" title="Day by day" description={zonesLine(calendar)}>
      {days.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">No blocked day known this year.</p>
      ) : (
        // One list for every width: the day beside its reasons on a wide screen, above them on a phone.
        <ol className="divide-y divide-border/40">
          {days.map((day) => {
            const relative = relativeLabel(day.day, calendar.today)
            return (
              <li
                key={day.day}
                id={dayAnchor(day.day)}
                aria-label={dayLabel(day.day)}
                className={cn(
                  // Where the address names it (#d-…), the shell brings it in sight and marks it.
                  'grid scroll-mt-18 gap-2 rounded-md px-1 py-3 sm:grid-cols-[11rem_1fr] sm:gap-4',
                  day.day < calendar.today && 'opacity-60',
                  day.day === calendar.today && 'bg-surface-raised/60',
                )}
              >
                <p className="flex flex-wrap items-center gap-2 self-start text-sm font-medium text-foreground">
                  {dayLabel(day.day, false)}
                  {relative && (
                    <Badge tone="neutral" variant="outline">
                      {relative}
                    </Badge>
                  )}
                </p>
                <ul className="space-y-2">
                  {day.blocks.map((block, index) => (
                    <li key={index} className="space-y-0.5">
                      <p className="flex flex-wrap items-center gap-2 text-sm">
                        <Badge tone={blockTone(block)} variant={block.kind === 'release' && !block.applies ? 'outline' : undefined}>
                          {blockLabel(block)}
                        </Badge>
                        <span>{blockName(block)}</span>
                      </p>
                      <p className="text-sm text-muted-foreground">
                        {blockSentence(block, calendar.timezone)}
                        {block.kind === 'config_closed' && block.also_us && (
                          <>
                            {' '}
                            <TextLink href={closedHref}>
                              Closed dates
                            </TextLink>
                          </>
                        )}
                      </p>
                    </li>
                  ))}
                </ul>
              </li>
            )
          })}
        </ol>
      )}
    </Panel>
  )
}

export function MarketCalendarPage() {
  const query = useQuery(MARKET_CALENDAR_QUERY)
  const calendar = query.data
  const [searchParams, setSearchParams] = useSearchParams()
  const view = useMemo(() => (calendar ? releaseView(searchParams, calendar) : null), [calendar, searchParams])
  const year = calendar ? chosenYear(calendar, searchParams.get('year')) : null
  const days = useMemo(() => (calendar && year !== null && view ? daysOfYear(calendar, year, view) : []), [calendar, year, view])
  const setView = (change: Partial<ReleaseView>) => {
    if (!calendar || !view) return
    setSearchParams((params) => withView(params, { ...view, ...change }, calendar), { replace: true })
  }

  const yearHref = (chosen: number) => {
    const params = new URLSearchParams(searchParams)
    params.set('year', String(chosen))
    return `?${params.toString()}`
  }
  const years = calendar ? yearsOf(calendar).map((each) => ({ id: String(each), label: String(each), href: yearHref(each) })) : []
  const closedHref = calendar?.closed_dates.link ? configKeyHref(calendar.closed_dates.link) : '/config'
  const newsHref = calendar?.news.link ? configKeyHref(calendar.news.link) : '/config'

  return (
    <>
      <PageHeader
        title="Market calendar"
        description="Every day the trader takes no entry, or fewer: US holidays and early closes, your closed dates, the US releases."
      />
      <QueryState query={query}>
        {(calendar) => year !== null && view && (
          <>
            <Notices calendar={calendar} />
            <Tiles calendar={calendar} year={year} days={daysOfYear(calendar, year)} />
            <div className="flex flex-wrap items-center justify-between gap-3">
              {/* Held to the page (a flex item grows to its content): on a narrow phone its tabs scroll. */}
              <Tabs
                className="min-w-0 max-w-full"
                tabs={years}
                value={String(year)}
                onChange={(chosen) => setSearchParams((params) => {
                  params.set('year', chosen)
                  return params
                }, { replace: true })}
                linkComponent={RouterLink}
                renderContent={false}
              />
              <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
                {calendar.news.on && (
                  <Switch label="Release windows" checked={view.windows} onChange={(checked) => setView({ windows: checked })} />
                )}
                {calendar.news.readable && calendar.news.all_events.length > 0 && (
                  <Switch
                    label="US releases not applied"
                    description="Blocking nothing: shown to look at, config.json unchanged"
                    checked={view.unapplied}
                    onChange={(checked) => setView({ unapplied: checked })}
                  />
                )}
              </div>
            </div>
            <Fold open={showsReleases(view, calendar) && calendar.news.all_events.length > 0} className="max-w-xl">
              <MultiSelect
                label="Release kinds"
                options={calendar.news.all_events.map((kind) => ({ value: kind, label: kind }))}
                value={view.kinds ?? calendar.news.all_events}
                onChange={(kinds) => setView({ kinds })}
                placeholder="No kind: no release shown"
              />
            </Fold>
            <TabPanel tabs={years} value={String(year)}>
              <YearPanel calendar={calendar} year={year} days={days} view={view} />
              <DaysPanel calendar={calendar} days={days} />
            </TabPanel>
            <p className="text-sm break-words text-muted-foreground">
              The US holidays and early closes come with WATA (<code>internal/market/data/us_market_calendar.csv</code>, known until{' '}
              {calendar.us.until ? formatDay(calendar.us.until) : 'nothing'}), as the release days do (<code>internal/market/data/macro_calendar.csv</code>
              {calendar.news.known_until ? `, known until ${formatDay(calendar.news.known_until)}` : ''}): a release brings their next year. The{' '}
              <TextLink href={closedHref}>
                closed dates
              </TextLink>{' '}
              and the{' '}
              <TextLink href={newsHref}>
                window around releases
              </TextLink>{' '}
              are set in Configuration.
            </p>
          </>
        )}
      </QueryState>
    </>
  )
}
