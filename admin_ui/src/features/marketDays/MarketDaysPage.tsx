// What kind of day each session of the index was, and how each backtest configuration did on it
// (GET /api/market-days, src/admin/market_days_service.py): a month of sessions coloured by their shape, a session
// whole in a panel beside it, and the configurations set against the kinds of day, each cell with how many sessions
// it holds. Everything the reader chose is in the address. Nothing here trades or changes config.json.

import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Button,
  ButtonLink,
  cn,
  ConfirmAction,
  DateRangeFilter,
  Disclosure,
  EmptyText,
  Field,
  FilterBar,
  Hint,
  MultiSelect,
  PageHeader,
  Panel,
  param,
  QueryState,
  rangeParams,
  SegmentedControl,
  Select,
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  Switch,
  Views,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useAddress, useAddressParam, useAddressRange } from 'ioiti-ui/react-router'
import { StickyNote } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'

import { useNarrow } from '@/components/useNarrow'
import { todayIn } from '@/features/prices/chartData'
import { notedLine } from '@/features/failures/failures'
import { api } from '@/lib/api'
import { plural } from '@/lib/plural'
import type { DayShape, MarketDayConfiguration, MarketDayReleaseFilter, MarketDays, MarketDaySession, MarketDayView } from '@/lib/types'

import { DayPanel } from './DayPanel'
import {
  bestMark,
  cityOf,
  cellSaid,
  configurationName,
  dayLabel,
  isMonth,
  lettersOf,
  lookLabel,
  lookSoFar,
  MAJOR_RELEASES,
  markedDays,
  monthBounds,
  monthGrid,
  monthLabel,
  monthOf,
  RELEASE_FILTER_LABELS,
  RELEASE_KINDS,
  sessionLines,
  SHAPE_GLYPHS,
  SHAPE_LABELS,
  SHAPE_NOTES,
  SHAPES,
  shapeLabel,
  shiftMonth,
  SIZE_LABELS,
  SIZES,
  STATUS_LABELS,
  typeLabel,
  windowHours,
} from './marketDays'
import type { DayCell } from './marketDays'
import { MARKET_DAYS_KEY, marketDaysQuery } from './marketDaysQuery'
import { ThresholdsDialog } from './ThresholdsDialog'
import { TypeMatrix } from './TypeMatrix'

// A shape's colour, always beside its sign and its word.
const SHAPE_CELL: Record<DayShape, string> = {
  trend_up: 'bg-positive/15 text-positive',
  trend_down: 'bg-negative/15 text-negative',
  reversal: 'bg-warning/15 text-warning',
  range: 'bg-info/15 text-info',
  mixed: 'bg-surface-raised text-muted-foreground',
}

const WEEK_HEADS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']
const DAY = /^\d{4}-\d{2}-\d{2}$/
const VIEWS: readonly MarketDayView[] = ['shape', 'size', 'gap', 'before', 'early_size', 'early_shape', 'release', 'release_kind']
const RELEASE_FILTERS: readonly MarketDayReleaseFilter[] = ['all', 'with', 'without']

// What the address keeps, each under its name; a default is not written.
const TEXT = param.text('')
const BY = param.oneOf(VIEWS, 'shape')
const PICKED = param.list()
const SHAPE_FILTER = param.list(SHAPES)
const SIZE_FILTER = param.list(SIZES)
// The live rule's real trades and days on paper are rows of their own unless hidden.
const REAL = param.oneOf(['show', 'hide'] as const, 'show')
// The sessions kept by their US releases, and the kinds that count (the four majors unless chosen).
const RELEASES = param.oneOf(RELEASE_FILTERS, 'all')
const KINDS = param.list(RELEASE_KINDS)

/** A row's letter, as a session and the legend write it. */
function Letter({ children }: { children: string }) {
  return (
    <span className="rounded-sm bg-surface px-1 font-mono leading-4 text-foreground" aria-hidden>
      {children}
    </span>
  )
}

function SessionCell({
  cell,
  session,
  noted,
  named,
  letters,
  href,
  chosen,
  marked,
  dimmed,
}: {
  cell: DayCell
  session: MarketDaySession
  /** What was noted of it, or null. */
  noted: string | null
  /** What each row is called: the configurations, and the live rules' own rows. */
  named: readonly MarketDayConfiguration[]
  letters: Record<string, string>
  href: string
  chosen: boolean
  marked: boolean
  dimmed: boolean
}) {
  const typed = session.status === 'typed' && session.shape !== null
  // A session under way has no type: what it looks like so far stands in its dashed cell.
  const look = lookSoFar(session)
  const best = bestMark(session, letters, named)
  const lines = sessionLines(session, letters, named)
  const kind = typeLabel(session)
  return (
    <Hint
      // The span around the link is the grid's cell: as wide as its column.
      className="flex w-full"
      content={
        <span className="block max-w-xs space-y-1 text-left">
          <span className="block font-medium">{dayLabel(session.day)}</span>
          {lines.map((line) => (
            <span key={line} className="block">
              {line}
            </span>
          ))}
          {noted && <span className="block">{noted}</span>}
        </span>
      }
    >
      <Link
        to={href}
        aria-current={chosen ? 'true' : undefined}
        aria-label={`${dayLabel(session.day)}: ${typed && kind ? kind : STATUS_LABELS[session.status]}${look ? `, ${lookLabel(look).toLowerCase()} after ${look.minutes} min` : ''}${best ? `. ${best.label}` : ''}${noted ? `. ${noted}` : ''}${marked ? '. In the marked cell' : ''}`}
        className={cn(
          'flex min-h-14 w-full flex-col justify-between gap-1 rounded-md px-1.5 py-1 text-xs transition-opacity sm:min-h-[4.5rem] sm:px-2',
          typed && session.shape ? SHAPE_CELL[session.shape] : 'border border-dashed border-muted-foreground/60 text-muted-foreground',
          dimmed && 'opacity-35',
          marked && 'ring-2 ring-foreground/70',
          chosen && 'ring-[3px] ring-foreground',
          'hover:underline',
        )}
      >
        <span className="flex items-start justify-between gap-1">
          <span className={cn('tabular-nums text-foreground', cell.today && 'font-semibold underline underline-offset-2')}>{cell.date}</span>
          <span className="flex items-center gap-1">
            {noted && <StickyNote aria-hidden className="size-3 text-foreground/70" />}
            {best && <Letter>{best.text}</Letter>}
          </span>
        </span>
        <span className="flex flex-col" aria-hidden>
          {typed && session.shape ? (
            <>
              <span className="font-medium">
                {SHAPE_GLYPHS[session.shape]}
                <span className="hidden sm:inline"> {shapeLabel(session.shape, session.direction)}</span>
              </span>
              <span className="flex min-h-4 items-center justify-between gap-1 text-foreground/80">
                <span className="hidden sm:inline">{session.size && session.size !== 'normal' ? SIZE_LABELS[session.size] : ''}</span>
                <span className="sm:hidden">{session.size === 'quiet' ? 'Q' : session.size === 'expansion' ? 'E' : ''}</span>
                {session.releases.length > 0 && <span className="size-1.5 rounded-full bg-foreground" />}
              </span>
            </>
          ) : look ? (
            <>
              <span className="font-medium">
                {SHAPE_GLYPHS[look.shape]}
                <span className="hidden sm:inline"> {SHAPE_LABELS[look.shape]}</span>
              </span>
              <span>
                <span className="hidden sm:inline">so far, {look.minutes} min</span>
                <span className="sm:hidden">…</span>
              </span>
            </>
          ) : (
            <span>
              <span className="hidden sm:inline">{STATUS_LABELS[session.status]}</span>
              <span className="sm:hidden">–</span>
            </span>
          )}
        </span>
      </Link>
    </Hint>
  )
}

/** What the calendar's marks are, in one row; how a session is read, on demand. */
function Legend({ data, letters, rules }: { data: MarketDays; letters: Record<string, string>; rules: readonly MarketDayConfiguration[] }) {
  const compared = data.picked.length > 1
  return (
    <div className="mt-4 space-y-3">
      <ul className="flex flex-wrap gap-x-4 gap-y-1.5 text-xs text-muted-foreground" aria-label="What the marks are">
        {SHAPES.map((shape) => (
          <li key={shape}>
            <Hint content={SHAPE_NOTES[shape]}>
              <span className="flex items-center gap-1.5">
                <span className={cn('inline-flex size-4 items-center justify-center rounded-sm', SHAPE_CELL[shape])} aria-hidden>
                  {SHAPE_GLYPHS[shape]}
                </span>
                {SHAPE_LABELS[shape]} ({data.frequencies.shapes[shape] ?? 0})
              </span>
            </Hint>
          </li>
        ))}
        <li className="flex items-center gap-1.5">
          <span className="inline-block size-4 rounded-sm border border-dashed border-muted-foreground/60" aria-hidden />
          No type
        </li>
        <li className="flex items-center gap-1.5">
          <span className="inline-block size-1.5 rounded-full bg-foreground" aria-hidden />
          US release
        </li>
        <li className="flex items-center gap-1.5">
          <StickyNote aria-hidden className="size-3" />
          Noted
        </li>
        {compared &&
          data.picked.map((id) => (
            <li key={id} className="flex min-w-0 items-center gap-1.5">
              <Letter>{letters[id]}</Letter>
              <span className="truncate">{configurationName(data.configurations, id)}</span>
            </li>
          ))}
      </ul>
      <Disclosure summary="How to read this">
        <div className="space-y-2 text-sm text-muted-foreground">
          <p>
            A size is written when it is not normal: quiet ({data.frequencies.sizes.quiet ?? 0}) or expansion (
            {data.frequencies.sizes.expansion ?? 0}), against the median range of the ten sessions before. A session without a type
            has too few prices, or is still under way: it says what it looks like so far. Weekends are not sessions.
          </p>
          {compared && (
            <p>
              The letter is the configuration that did best that session; “=” when the best two are within 0.05 point. One
              session's best says little: the table below counts them.
            </p>
          )}
          {rules.length > 0 && (
            <p>
              A live rule's own results are in each session's hint and in the table
              {rules.map((row) => ` · ${letters[row.id]} ${row.name}`).join('')}; never the day's best, being one strategy read
              again.
            </p>
          )}
        </div>
      </Disclosure>
    </div>
  )
}

function Calendar({
  data,
  named,
  rules,
  month,
  today,
  letters,
  chosenDay,
  marked,
  filtered,
  hrefOf,
  monthHref,
  onUnmark,
}: {
  data: MarketDays
  named: readonly MarketDayConfiguration[]
  /** The live rules' own rows that are shown. */
  rules: readonly MarketDayConfiguration[]
  month: string
  today: string
  letters: Record<string, string>
  chosenDay: string | null
  /** The sessions of the cell pressed in the table, and whose they are. */
  marked: { days: Set<string>; said: string } | null
  /** Shapes or sizes are held to some: the others are dimmed. */
  filtered: boolean
  hrefOf: (day: string) => string
  monthHref: (month: string) => string
  onUnmark: () => void
}) {
  const view = useMemo(() => monthGrid(month, data.sessions, today), [month, data.sessions, today])
  const bounds = monthBounds(data.first, data.last, today)
  const earlier = shiftMonth(month, -1)
  const later = shiftMonth(month, 1)
  const inMonth = data.sessions.filter((session) => monthOf(session.day) === month)
  const shown = data.windows.find((window) => window.name === data.window)
  return (
    <Panel
      bar
      id="calendar"
      title={view.label}
      description={
        marked ? (
          <>
            Ringed: {marked.said}.{' '}
            <Button variant="link" size="sm" className="h-auto p-0" onClick={onUnmark}>
              Show every session
            </Button>
          </>
        ) : (
          `${shown ? `${shown.label}, ${windowHours(shown)}. ` : ''}Each session in the colour of its shape; a session leads to its panel.`
        )
      }
      action={
        <span className="flex items-center gap-2">
          {earlier >= bounds.first ? (
            <ButtonLink
              href={monthHref(earlier)}
              rel="prev"
              shortcut="p"
              variant="outline"
              size="sm"
              aria-label={`Earlier: ${monthLabel(earlier)}`}
            >
              ←
            </ButtonLink>
          ) : (
            <Button variant="outline" size="sm" disabled aria-label="No earlier month">
              ←
            </Button>
          )}
          {later <= bounds.last ? (
            <ButtonLink
              href={monthHref(later)}
              rel="next"
              shortcut="n"
              variant="outline"
              size="sm"
              aria-label={`Later: ${monthLabel(later)}`}
            >
              →
            </ButtonLink>
          ) : (
            <Button variant="outline" size="sm" disabled aria-label="No later month">
              →
            </Button>
          )}
        </span>
      }
    >
      <Views value={month} order={[earlier, month, later]}>
        <div
          className="grid grid-cols-[repeat(5,minmax(0,1fr))_1.5rem_1.5rem] gap-1 sm:grid-cols-[repeat(5,minmax(0,1fr))_2.25rem_2.25rem] sm:gap-1.5"
          role="group"
          aria-label={`Sessions of ${view.label}`}
        >
          {WEEK_HEADS.map((head, index) => (
            <span key={head} className="pb-1 text-center text-xs text-muted-foreground" aria-hidden>
              {index < 5 ? head : head.slice(0, 1)}
            </span>
          ))}
          {view.weeks.flatMap((week, row) =>
            week.map((cell, column) => {
              const key = `${row}-${column}`
              if (!cell) return <span key={key} />
              const session = cell.session
              if (!session) {
                return (
                  <span
                    key={key}
                    className={cn(
                      'flex min-h-14 items-start justify-start rounded-md px-1.5 py-1 text-xs tabular-nums text-muted-foreground/60 sm:min-h-[4.5rem] sm:px-2',
                      cell.weekend && 'justify-center px-0 sm:px-0',
                      cell.today && 'font-semibold text-foreground underline underline-offset-2',
                    )}
                    aria-hidden
                  >
                    {cell.date}
                  </span>
                )
              }
              const isMarked = marked?.days.has(session.day) ?? false
              const dimmed = marked ? !isMarked : filtered && session.status === 'typed' && !session.matches
              return (
                <SessionCell
                  key={key}
                  cell={cell}
                  session={session}
                  noted={notedLine(data.noted[session.day])}
                  named={named}
                  letters={letters}
                  href={hrefOf(session.day)}
                  chosen={chosenDay === session.day}
                  marked={isMarked}
                  dimmed={dimmed}
                />
              )
            }),
          )}
        </div>
        {inMonth.length === 0 && <EmptyText className="mt-3">No session of {view.label} is kept in the period shown.</EmptyText>}
      </Views>
      <Legend data={data} letters={letters} rules={rules} />
    </Panel>
  )
}

function Notices({ data }: { data: MarketDays }) {
  const pending = data.assets.filter((asset) => asset.pending > 0)
  const shown = data.assets.find((asset) => asset.ref === data.asset)
  return (
    <>
      {shown && !shown.bars && (
        <Alert tone="warning">
          <AlertDescription>
            No bar of {data.asset} is recorded here: its sessions cannot be computed. The Capital.com feed, or Dukascopy's
            history of the index, gives them.
          </AlertDescription>
        </Alert>
      )}
      {pending.length > 0 && (
        <Alert tone="info">
          <AlertDescription>
            Still computing, a few sessions at a time: {pending.map((asset) => `${asset.pending} of ${asset.ref}`).join(', ')}. The
            page reads them as they come.
          </AlertDescription>
        </Alert>
      )}
      {!data.backtests && (
        <Alert tone="neutral">
          <AlertDescription>Backtests are switched off (admin.backtests_enabled): the sessions are typed, without results.</AlertDescription>
        </Alert>
      )}
      {data.lockbox && (
        <Alert tone="neutral">
          <AlertDescription>
            Sessions from {dayLabel(data.lockbox.from, false)}
            {data.lockbox.to ? ` to ${dayLabel(data.lockbox.to, false)}` : ' on'} are in the lock box: they are typed, and their
            results are in no cell and no ranking.
          </AlertDescription>
        </Alert>
      )}
    </>
  )
}

export function MarketDaysPage() {
  const narrow = useNarrow()
  const [address, update] = useAddress()
  const [range, setRange] = useAddressRange('period', { default: 'all' })
  const [asset, setAsset] = useAddressParam('asset', TEXT)
  const [windowName, setWindowName] = useAddressParam('window', TEXT)
  const [by] = useAddressParam('by', BY)
  const [picked, setPicked] = useAddressParam('configurations', PICKED)
  const [shapes, setShapes] = useAddressParam('shape', SHAPE_FILTER)
  const [sizes, setSizes] = useAddressParam('size', SIZE_FILTER)
  const [mark] = useAddressParam('mark', TEXT)
  const [real] = useAddressParam('real', REAL)
  const [releases] = useAddressParam('releases', RELEASES)
  const [kinds, setKinds] = useAddressParam('kinds', KINDS)
  const day = DAY.test(address.get('day') ?? '') ? address.get('day') : null
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [recomputing, setRecomputing] = useState(false)

  const period = rangeParams(range)
  const query = useQuery(
    marketDaysQuery({
      from: period.from,
      to: period.to,
      asset: asset || null,
      window: windowName || null,
      by,
      configurations: picked,
      shapes,
      sizes,
      real: real !== 'hide',
      releases: releases === 'all' ? undefined : releases,
      kinds,
    }),
  )
  const data = query.data
  // The live rules' own rows are named like the configurations wherever a row is named.
  const shownRules = useMemo(() => (data?.real ? data.rules : []), [data])
  const letters = useMemo(() => lettersOf(data?.picked ?? [], shownRules), [data, shownRules])
  const named = useMemo(() => [...shownRules, ...(data?.configurations ?? [])], [shownRules, data])
  const recompute = useAction({
    mutationFn: () => api.recomputeMarketDays({ asset: data?.asset }),
    invalidates: [MARKET_DAYS_KEY],
    failure: 'inline',
    success: (asked) => ({
      title: 'Computing the sessions again',
      description: `${asked.sessions} session${asked.sessions === 1 ? '' : 's'} of ${asked.asset}, a few at a time.`,
    }),
    onSuccess: () => setRecomputing(false),
  })

  const today = data ? todayIn(data.market_timezone) : ''
  const asked = address.get('month')
  const month = isMonth(asked) ? asked : monthOf(day ?? data?.last ?? today)
  const marked = data ? markedDays(data.matrix, mark || null) : null

  const hrefWith = (change: Record<string, string | null>) => {
    const params = new URLSearchParams(address)
    for (const [name, value] of Object.entries(change)) {
      if (value === null) params.delete(name)
      else params.set(name, value)
    }
    const search = params.toString()
    return search ? `?${search}` : '?'
  }
  // A session opened shows its own month behind it; one read on another index's prices is opened on that index.
  const hrefOf = (session: string, other?: string | null) =>
    hrefWith({ day: session, month: monthOf(session), ...(other ? { asset: other === data?.assets[0]?.ref ? null : other } : {}) })
  const close = () => update({ day: null })
  const chooseWindow = (name: string) => setWindowName(data && name === data.windows[0]?.name ? '' : name)

  const panel =
    day && data ? (
      <DayPanel
        day={day}
        asset={data.asset}
        windowName={data.window}
        picked={data.picked}
        real={data.real}
        letters={letters}
        hrefOf={hrefOf}
        onWindow={chooseWindow}
        backtests={data.backtests}
      />
    ) : null

  return (
    <>
      <PageHeader
        title="Market days"
        description="What kind of day each session of the index was, once it is over, and how each backtest configuration did on it."
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}>
              Thresholds
            </Button>
            <Button variant="ghost" size="sm" disabled={!data} onClick={() => setRecomputing(true)}>
              Compute again
            </Button>
          </>
        }
      />
      <QueryState query={query} className="flex flex-col gap-6">
        {(data) => (
          <>
            <Notices data={data} />
            <FilterBar
              align="end"
              label="What the calendar and the table show"
              end={<DateRangeFilter value={range} onChange={setRange} />}
            >
              {data.assets.length > 1 && (
                <Field label="Index">
                  <Select
                    value={data.asset}
                    onChange={(event) => setAsset(event.target.value === data.assets[0]?.ref ? '' : event.target.value)}
                    options={data.assets.map((each) => ({ value: each.ref, label: `${each.ref} (${each.sessions} sessions)` }))}
                  />
                </Field>
              )}
              {data.windows.length > 1 &&
                (narrow ? (
                  // A list on a phone: side by side, the windows run past its edge.
                  <Field label="Window of the session">
                    <Select
                      value={data.window}
                      onChange={(event) => chooseWindow(event.target.value)}
                      options={data.windows.map((window) => ({ value: window.name, label: window.label }))}
                    />
                  </Field>
                ) : (
                  <SegmentedControl
                    label="Window of the session"
                    value={data.window}
                    onChange={chooseWindow}
                    options={data.windows.map((window) => ({ value: window.name, label: window.label }))}
                  />
                ))}
              {data.backtests && (
                <Field label="Configurations" htmlFor="market-days-configurations" className="min-w-[16rem] max-w-md">
                  <MultiSelect
                    id="market-days-configurations"
                    value={data.picked}
                    onChange={(ids) => {
                      setPicked(ids)
                      if (mark) update({ mark: null })
                    }}
                    max={6}
                    maxChips={3}
                    options={data.configurations.map((each) => ({
                      value: each.id,
                      label: each.name,
                      description: `${each.from ?? '?'} to ${each.to ?? '?'}${each.nightly ? ' · made again each evening' : ''}${each.stale ? ' · older code' : ''}`,
                    }))}
                    placeholder="Those made again each evening"
                  />
                </Field>
              )}
              <Field label="Shapes" htmlFor="market-days-shapes" className="min-w-[10rem]">
                <MultiSelect
                  id="market-days-shapes"
                  value={shapes}
                  onChange={(chosen) => {
                    setShapes(chosen as DayShape[])
                    if (mark) update({ mark: null })
                  }}
                  options={SHAPES.map((shape) => ({ value: shape, label: SHAPE_LABELS[shape] }))}
                  placeholder="Every shape"
                  maxChips={2}
                />
              </Field>
              <Field label="Sizes" htmlFor="market-days-sizes" className="min-w-[10rem]">
                <MultiSelect
                  id="market-days-sizes"
                  value={sizes}
                  onChange={(chosen) => {
                    setSizes(chosen as typeof sizes)
                    if (mark) update({ mark: null })
                  }}
                  options={SIZES.map((size) => ({ value: size, label: SIZE_LABELS[size] }))}
                  placeholder="Every size"
                  maxChips={2}
                />
              </Field>
              <SegmentedControl
                label="US releases"
                value={data.releases}
                onChange={(next) => update({ releases: next === 'all' ? null : next, mark: null })}
                options={RELEASE_FILTERS.map((each) => ({ value: each, label: RELEASE_FILTER_LABELS[each] }))}
              />
              <Field label="Releases that count" htmlFor="market-days-kinds" className="min-w-[11rem]">
                <MultiSelect
                  id="market-days-kinds"
                  value={kinds}
                  onChange={(chosen) => {
                    setKinds(chosen as typeof kinds)
                    if (mark) update({ mark: null })
                  }}
                  options={data.release_kinds_known.map((kind) => ({
                    value: kind,
                    label: kind,
                    description: MAJOR_RELEASES.includes(kind) ? undefined : 'Kept in the calendar from late 2026',
                  }))}
                  placeholder={MAJOR_RELEASES.join(', ')}
                  maxChips={3}
                />
              </Field>
              {data.backtests && data.rules.length > 0 && (
                <Switch
                  label="Real trades and paper days"
                  description="The live rule's own results, as rows R and P"
                  checked={data.real}
                  onChange={(on) => update({ real: on ? null : 'hide', mark: null })}
                />
              )}
            </FilterBar>

            {data.first === null ? (
              <Panel title="No session yet">
                <EmptyText>
                  No session of {data.asset} is kept yet: they are computed from its one-minute bars, a few at a time, once it
                  has some.
                </EmptyText>
              </Panel>
            ) : (
              <>
                <Calendar
                  data={data}
                  named={named}
                  rules={shownRules}
                  month={month}
                  today={today}
                  letters={letters}
                  chosenDay={day}
                  marked={marked && { days: marked.days, said: cellSaid(marked, named) }}
                  filtered={shapes.length > 0 || sizes.length > 0 || data.releases !== 'all'}
                  hrefOf={hrefOf}
                  monthHref={(other) => hrefWith({ month: other })}
                  onUnmark={() => update({ mark: null })}
                />
                {data.backtests && (
                  <Panel
                    expandable
                    id="by-kind"
                    title="Configurations by kind of day"
                    description={`${data.from ? `${dayLabel(data.from, false)} to ${dayLabel(data.to ?? data.from, false)}` : 'No session in the period'}, ${plural(data.frequencies.typed, 'typed session')}${
                      shapes.length + sizes.length > 0 || data.releases !== 'all' ? ', held to the sessions the filters keep' : ''
                    }.`}
                  >
                    <TypeMatrix
                      matrix={data.matrix}
                      by={data.by}
                      views={data.views}
                      onBy={(view) => update({ by: view === 'shape' ? null : view, mark: null })}
                      mark={mark || null}
                      onMark={(next) => update({ mark: next })}
                      letters={letters}
                      configurations={named}
                      outside={data.outside}
                      sessions={data.sessions}
                      releaseKinds={data.release_kinds}
                      earlyCut={data.early_cut}
                      hrefOf={hrefOf}
                    />
                  </Panel>
                )}
              </>
            )}
            <p className="text-sm text-muted-foreground">
              A session is a weekday of {cityOf(data.market_timezone)}, whose clock your market hours follow
              {data.market_timezone !== data.trading_timezone
                ? `; nothing here is read on ${cityOf(data.trading_timezone)}'s clock but the hints that say so`
                : ''}
              . The prices are the broker's middle price, and what stands for volume is a count of quote changes.
            </p>
          </>
        )}
      </QueryState>

      <Sheet open={Boolean(day && data)} onOpenChange={(open) => { if (!open) close() }}>
        <SheetContent side="right" size="lg" resizable fullWidthBelow={640}>
          <SheetHeader>
            <SheetTitle>{day ? dayLabel(day) : 'Session'}</SheetTitle>
            <SheetDescription>
              {data ? `${data.asset}, times in ${cityOf(data.market_timezone)}` : ''}
            </SheetDescription>
          </SheetHeader>
          <SheetBody>{panel}</SheetBody>
        </SheetContent>
      </Sheet>

      <ThresholdsDialog open={settingsOpen} onClose={() => setSettingsOpen(false)} windowName={data?.window} />
      <ConfirmAction
        open={recomputing}
        onOpenChange={setRecomputing}
        title="Compute the sessions again"
        description={`Every session of ${data?.asset ?? 'the index'} is computed again from the bars kept now, a few at a time. Its type, the thresholds and the backtests' results are not changed.`}
        warning="A session whose bars were removed since (a retention) comes back without figures."
        gesture="button"
        confirmLabel="Compute them again"
        pending={recompute.isPending}
        error={recompute.error}
        onConfirm={() => recompute.mutate()}
      />
    </>
  )
}
