import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Button,
  cn,
  DateRangePicker,
  Fold,
  FollowEnd,
  formatDateTime,
  formatDay,
  lastDays,
  Panel,
  ProgressBar,
  QueryState,
  rangeParams,
  SelectMenu,
  Switch,
  useDescribeError,
  WorkState,
} from 'ioiti-ui'
import type { DateRange } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { Download, Square } from 'lucide-react'
import { useMemo, useState } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import type { PriceCoverage, PriceCoverageDay, PriceFetchStatus } from '@/lib/types'

import { fetchProgress, KEEP_DAYS, keepSentence } from './providers'

const DAY_STATE: Record<PriceCoverageDay['state'], { label: string; className: string }> = {
  ready: { label: 'ready', className: 'bg-positive' },
  partial: { label: 'ready, its last hours not published yet', className: 'bg-positive/50' },
  incomplete: { label: 'some hours fetched', className: 'bg-warning' },
  missing: { label: 'not fetched', className: 'border border-border' },
  unavailable: { label: 'nothing at the source', className: 'bg-muted-foreground/40' },
  closed: { label: 'market closed', className: '' },
}
// In the order they are explained under the days.
const LEGEND: PriceCoverageDay['state'][] = ['ready', 'partial', 'incomplete', 'missing', 'unavailable']

const FETCH_STATE: Record<PriceFetchStatus['state'], string> = {
  idle: '',
  running: 'Downloading',
  done: 'Downloaded',
  incomplete: 'Ended with days still missing: the server refused part of it. Run the same period again.',
  stopped: 'Stopped. What was fetched is kept.',
  failed: 'The download failed.',
  interrupted: 'Interrupted when the admin restarted. What was fetched is kept.',
}

interface Month {
  label: string
  days: PriceCoverageDay[]
}

/** The days by month, weekends left out: nothing is ever fetched for them. */
function byMonth(days: readonly PriceCoverageDay[]): Month[] {
  const months = new Map<string, PriceCoverageDay[]>()
  for (const day of days) {
    if (day.state === 'closed') continue
    const key = day.day.slice(0, 7)
    months.set(key, [...(months.get(key) ?? []), day])
  }
  return [...months.entries()].map(([key, monthDays]) => ({
    label: new Intl.DateTimeFormat('en-GB', { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(
      new Date(`${key}-01T00:00:00Z`),
    ),
    days: monthDays,
  }))
}

/** The days of a period, month by month, each a square of the colour of what there is of it. */
export function Coverage({ days }: { days: readonly PriceCoverageDay[] }) {
  const months = useMemo(() => byMonth(days), [days])
  return (
    <div className="flex flex-col gap-2">
      {months.map((month) => (
        <div key={month.label} className="flex items-center gap-3">
          <span className="w-16 shrink-0 text-xs text-muted-foreground">{month.label}</span>
          <ul className="flex flex-wrap gap-1" aria-label={`Prices of ${month.label}`}>
            {month.days.map((day) => (
              <li
                key={day.day}
                title={`${formatDay(day.day)}: ${DAY_STATE[day.state].label}${
                  day.state === 'incomplete' ? ` (${day.hours} of ${day.hours_expected} hours)` : ''
                }`}
                className={cn('size-3 rounded-[3px]', DAY_STATE[day.state].className)}
              >
                <span className="sr-only">
                  {formatDay(day.day)}: {DAY_STATE[day.state].label}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ))}
      <ul className="mt-1 flex flex-wrap items-center gap-4 text-xs text-muted-foreground" aria-hidden>
        {/* The three every period has, and the two rarer ones when a day is in one of them. */}
        {LEGEND.filter(
          (state) => ['ready', 'incomplete', 'missing'].includes(state) || days.some((day) => day.state === state),
        ).map((state) => (
          <li key={state} className="flex items-center gap-1.5">
            <span className={cn('size-3 rounded-[3px]', DAY_STATE[state].className)} />
            {DAY_STATE[state].label}
          </li>
        ))}
      </ul>
    </div>
  )
}

/** The download that runs, or the last one: how far it is, then what it left, its last lines under it. */
function Fetched({ coverage, elsewhere }: { coverage: PriceCoverage; elsewhere: string | null }) {
  const download = coverage.fetch
  const running = download.state === 'running'
  // The days read are of the instrument shown: of another's download they say nothing.
  const progress = elsewhere ? null : fetchProgress(coverage)
  // Said once, by the panel of its own instrument.
  const endedWell = download.state === 'done' && !elsewhere
  const sentence = (
    <>
      {download.automatic && download.state === 'incomplete'
        ? 'Ended with days still missing: the server refused part of it. The service will ask again later.'
        : FETCH_STATE[download.state]}{' '}
      {download.from && (
        <span className="text-muted-foreground">
          ({elsewhere ? `${elsewhere}, ` : ''}
          {formatDay(download.from)} to {formatDay(download.to)})
        </span>
      )}
    </>
  )
  return (
    <>
      {/* WorkState says by itself that it ended well. */}
      <div aria-live={endedWell ? 'off' : 'polite'}>
        <WorkState
          pending={running}
          done={endedWell}
          doneText={FETCH_STATE.done}
          work={
            <ProgressBar
              size="sm"
              label={<span className="text-sm text-foreground">{sentence}</span>}
              value={progress?.fetched}
              max={progress?.days}
              valueText={progress ? `${progress.fetched} of ${progress.days} day${progress.days === 1 ? '' : 's'} fetched` : undefined}
            />
          }
        >
          <p className="text-sm">{sentence}</p>
        </WorkState>
      </div>
      {download.lines.length > 0 && (
        // Apart from what ends: the same lines before and after. The last one in sight as they come, until one reads further up.
        <div className="mt-2 max-h-40 overflow-auto">
          <FollowEnd of={download.started_at} live={running}>
            <pre className="whitespace-pre-wrap font-mono text-xs text-muted-foreground">{download.lines.join('\n')}</pre>
          </FollowEnd>
        </div>
      )}
    </>
  )
}

interface HistoryPanelProps {
  /**
   * Another Dukascopy instrument than the history kept up to date, which is
   * the one shown when this is left out.
   */
  label?: string
  /** What the panel is called, and what its days are said to be of. */
  title?: string
  name?: string
}

/** Which days of Dukascopy's history are there, and the download of more. */
export function HistoryPanel({ label, title = 'Prices', name = 'the index' }: HistoryPanelProps) {
  const { timezone } = useSession()
  const describe = useDescribeError()
  const [range, setRange] = useState<DateRange>(() => lastDays(30))
  const period = rangeParams(range)

  const coverageQuery = useQuery({
    // The history kept up to date under the key every page shares, any other under its label.
    queryKey: label ? ['history-coverage', label] : ['history-coverage'],
    queryFn: () => api.historyCoverage({}, label),
    // While a download runs its messages and the days it completes are worth following.
    refetchInterval: (query) => (query.state.data?.fetch.state === 'running' ? 3_000 : 60_000),
  })
  const coverage = coverageQuery.data
  const fetching = coverage?.fetch.state === 'running'
  // One download at a time, whatever the instrument: the one running may be of another.
  const fetchedLabel = coverage?.fetch.label ?? 'us100'
  const elsewhere = coverage !== undefined && fetchedLabel !== coverage.label

  const fetchMutation = useAction({
    mutationFn: () => api.fetchHistory({ from: period.from ?? '', to: period.to ?? '' }, label),
    invalidates: [['history-coverage']],
    failure: 'inline',
  })
  const stopMutation = useAction({ mutationFn: api.stopFetchingHistory, invalidates: [['history-coverage']], failure: 'inline' })
  const keepMutation = useAction({ mutationFn: api.keepHistory, invalidates: [['history-coverage']], failure: 'inline' })
  const failure = fetchMutation.error ?? stopMutation.error ?? keepMutation.error
  const keep = label ? undefined : coverage?.keep
  const keepDays = keep ? [...new Set([...KEEP_DAYS, keep.days])].sort((a, b) => a - b) : KEEP_DAYS

  return (
    <Panel
      title={title}
      description={
        coverage?.ready.first
          ? `${coverage.ready.count} day${coverage.ready.count === 1 ? '' : 's'} of ${name} fetched, from ${formatDay(coverage.ready.first)} to ${formatDay(coverage.ready.last)}.`
          : 'No day of prices yet: fetch some below.'
      }
    >
      <QueryState query={coverageQuery}>
        {(coverage) => (
          <div className="flex flex-col gap-5">
            <Coverage days={coverage.days} />

            {keep && (
              <div className="flex flex-col gap-3 border-t border-border/60 pt-4">
                <Switch
                  label="Keep the prices up to date"
                  description={keepSentence(keep, (moment) => formatDateTime(moment, timezone, false))}
                  checked={keep.enabled}
                  disabled={keepMutation.isPending}
                  onChange={(enabled) => keepMutation.mutate({ enabled, days: keep.days })}
                />
                <div className="max-w-56">
                  <SelectMenu
                    label="How far back"
                    options={keepDays.map((days) => ({ value: String(days), label: `${days} days` }))}
                    value={String(keep.days)}
                    onChange={(days) => keepMutation.mutate({ enabled: keep.enabled, days: Number(days) })}
                  />
                </div>
                <p className="text-sm text-muted-foreground">
                  The service then fetches what is missing by itself: the newest days first, a few at a time, only while
                  the market is closed, and it waits longer each time the source stops answering. A day of prices takes
                  about 5 MB of disk.
                </p>
              </div>
            )}

            <div className="flex flex-col gap-3 border-t border-border/60 pt-4">
              <div className="flex flex-wrap items-center gap-2">
                <DateRangePicker
                  value={range}
                  onChange={setRange}
                  placeholder="Period to fetch"
                  align="start"
                  locale="en-GB"
                  weekStartsOn={1}
                  disabled={fetching}
                />
                {fetching ? (
                  <Button
                    variant="outline"
                    size="sm"
                    leftIcon={<Square className="size-3.5" />}
                    pending={stopMutation.isPending}
                    onClick={() => stopMutation.mutate()}
                  >
                    Stop the download
                  </Button>
                ) : (
                  <Button
                    size="sm"
                    leftIcon={<Download className="size-3.5" />}
                    disabled={!period.from || !period.to}
                    pending={fetchMutation.isPending}
                    onClick={() => fetchMutation.mutate()}
                  >
                    Fetch these days
                  </Button>
                )}
              </div>
              <p className="text-sm text-muted-foreground">
                From Dukascopy, another broker than the one WATA trades with. Its server refuses many requests: a
                month takes hours, and usually several downloads of the same period. One runs at a time.
              </p>

              {failure && (
                <Alert tone="danger" role="alert">
                  <AlertDescription>{describe(failure)}</AlertDescription>
                </Alert>
              )}

              <Fold open={coverage.fetch.state !== 'idle'} className="rounded-xl border border-border/60 p-3">
                <Fetched coverage={coverage} elsewhere={elsewhere ? fetchedLabel : null} />
              </Fold>
            </div>
          </div>
        )}
      </QueryState>
    </Panel>
  )
}
