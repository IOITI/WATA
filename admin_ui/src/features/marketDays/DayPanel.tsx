// A session whole (GET /api/market-days/days/{day}): its type and why, its minute bars with the window's average
// price, its figures, and how the configurations did on it. Drawn in a sheet beside the calendar, or in the page's
// own place on a phone (MarketDaysPage.tsx): this file is the content of both. What it looked like after its first
// minutes and the sessions like it are read apart (DayAlike.tsx): they wait for no chart, and no chart for them.
// From one session to the next, what says a session goes from the one to the other; the titles and the choices stay.

import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  ButtonLink,
  CheckList,
  DescriptionList,
  Disclosure,
  Hint,
  KpiGrid,
  KpiTile,
  QueryState,
  Section,
  SegmentedControl,
  SignedValue,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
  Views,
} from 'ioiti-ui'
import { useState } from 'react'

import type { MarketDayDetail, MarketDayRanked } from '@/lib/types'

import { DayAlike } from './DayAlike'
import { DayNotes } from './DayNotes'
import { MarketDayChart } from './MarketDayChart'
import {
  cityOf,
  clockIn,
  keyFigures,
  otherFigures,
  SHAPE_GLYPHS,
  shapeLabel,
  SIZE_LABELS,
  STATUS_LABELS,
  resultHref,
  rowHref,
  STATUS_NOTES,
  whyOf,
  windowInSentence,
} from './marketDays'
import { marketDayQuery } from './marketDaysQuery'

// A link in a line of text, as TextLink draws it: this one takes a key.
const BESIDE = 'font-normal underline underline-offset-2'

// Why a run's day gave no result (src/backtest/run.py); a session outside the run's days has no status.
const UNTESTED: Record<string, string> = {
  no_recorded_turbos: 'no turbo recorded that day',
  no_strategy_bars: 'no bar for its script that day',
  closed: 'a closed day in its settings',
}

function Ranking({ ranked, letters }: { ranked: MarketDayRanked[]; letters: Record<string, string> }) {
  return (
    <Table aria-label="How the configurations did on this session" density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Rank</TableHeaderCell>
          <TableHeaderCell>Configuration</TableHeaderCell>
          <TableHeaderCell numeric>Result</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
          <TableHeaderCell numeric>
            <Hint content="The deepest fall of its closed results on the way, in points">
              <span>Fall</span>
            </Hint>
          </TableHeaderCell>
          <TableHeaderCell>
            <span className="sr-only">The day it was read from</span>
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {ranked.map((entry) => (
          <TableRow key={entry.configuration} className={entry.best ? 'bg-positive/10' : entry.worst ? 'bg-negative/10' : undefined}>
            <TableCell>
              {entry.tied ? (
                <Hint content="Within 0.05 point of another: the same result, to a hair">
                  <span>{entry.rank} =</span>
                </Hint>
              ) : (
                entry.rank
              )}
            </TableCell>
            <TableCell>
              <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                {letters[entry.configuration] && (
                  <span className="font-mono text-xs text-muted-foreground" aria-hidden>
                    {letters[entry.configuration]}
                  </span>
                )}
                <TextLink href={rowHref({ id: entry.configuration, kind: entry.kind, rule: entry.rule })}>{entry.name}</TextLink>
                {entry.best && <Badge tone="success">Best</Badge>}
                {entry.worst && <Badge tone="danger">Worst</Badge>}
                {entry.partial && (
                  <Hint content="The recorder listened for less than the whole day: some of its signals had no turbo to trade">
                    <Badge tone="warning" variant="outline">
                      In part
                    </Badge>
                  </Hint>
                )}
                {entry.stale && (
                  <Hint
                    content={
                      entry.kind
                        ? 'Its day on paper was made with older backtest code: paper trading makes it again'
                        : "Its run was made with older backtest code: make it again for today's"
                    }
                  >
                    <Badge tone="neutral" variant="outline">
                      Older code
                    </Badge>
                  </Hint>
                )}
              </span>
            </TableCell>
            <TableCell numeric>
              <SignedValue value={entry.percent} kind="percent" />
            </TableCell>
            <TableCell numeric>{entry.trades === 0 ? '0' : `${entry.wins}/${entry.trades} won`}</TableCell>
            <TableCell numeric>{entry.drawdown < 0 ? <SignedValue value={entry.drawdown} kind="percent" /> : '—'}</TableCell>
            <TableCell>
              {resultHref(entry) && (
                <TextLink href={resultHref(entry) ?? ''}>{entry.kind ? 'Real, paper and backtest' : 'Its day'}</TextLink>
              )}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Detail({
  detail,
  windowName,
  picked,
  real,
  letters,
  hrefOf,
  onWindow,
  every,
  onEvery,
  backtests,
}: {
  detail: MarketDayDetail
  windowName: string
  picked: readonly string[]
  real: boolean
  letters: Record<string, string>
  hrefOf: (day: string, asset?: string | null) => string
  onWindow: (name: string) => void
  every: boolean
  onEvery: (every: boolean) => void
  backtests: boolean
}) {
  const window = detail.windows.find((each) => each.name === windowName) ?? detail.windows[0]
  const features = window?.features ?? null
  const kind = window?.type ?? null
  const ranked = (window && detail.ranking[window.name]) ?? []
  const marketCity = cityOf(detail.market_timezone)
  const reasons = kind ? whyOf(kind) : []
  // Opened on a session, still open on the next.
  const [whyOpen, setWhyOpen] = useState(false)
  const [figuresOpen, setFiguresOpen] = useState(false)
  // The session before comes from the left and the one after from the right; any other fades in its place.
  const days = [detail.earlier, detail.day, detail.later].filter((day) => day !== null)

  return (
    <div className="space-y-5">
      <Views value={detail.day} order={days}>
        <div className="flex flex-wrap items-center gap-2">
          {kind ? (
            <>
              <Badge tone="info">
                <span aria-hidden>{SHAPE_GLYPHS[kind.shape]} </span>
                {shapeLabel(kind.shape, kind.direction)}
              </Badge>
              {kind.size && <Badge tone="neutral">{SIZE_LABELS[kind.size]}</Badge>}
            </>
          ) : (
            window && <Badge tone="neutral">{STATUS_LABELS[window.status]}</Badge>
          )}
          {detail.us === 'early_close' && <Badge tone="warning">Early close{detail.us_name ? `: ${detail.us_name}` : ''}</Badge>}
          {detail.us === 'closed' && <Badge tone="danger">US market closed{detail.us_name ? `: ${detail.us_name}` : ''}</Badge>}
          {detail.releases.map((release) => (
            <Hint
              key={`${release.event}-${release.at}`}
              content={`Scheduled at ${release.time_new_york} New York${
                detail.trading_timezone !== 'America/New_York' ? ` (${clockIn(release.at, detail.trading_timezone)} in ${cityOf(detail.trading_timezone)})` : ''
              }`}
            >
              <Badge tone="warning" variant="outline">
                {release.event} {release.time_new_york}
              </Badge>
            </Hint>
          ))}
        </div>
      </Views>

      <div className="flex flex-wrap items-center justify-between gap-3">
        {detail.windows.length > 1 && window && (
          <SegmentedControl
            label="Window of the session"
            size="sm"
            value={window.name}
            onChange={onWindow}
            options={detail.windows.map((each) => ({ value: each.name, label: each.label }))}
          />
        )}
        <p className="flex gap-4 text-sm">
          {detail.earlier && (
            <ButtonLink href={hrefOf(detail.earlier)} rel="prev" shortcut="p" variant="link" className={BESIDE}>
              ← Session before
            </ButtonLink>
          )}
          {detail.later && (
            <ButtonLink href={hrefOf(detail.later)} rel="next" shortcut="n" variant="link" className={BESIDE}>
              Session after →
            </ButtonLink>
          )}
        </p>
      </div>

      <Views value={detail.day} order={days}>
        <div className="space-y-5">
          {window && window.status !== 'typed' && (
            <Alert tone="neutral">
              <AlertDescription>{STATUS_NOTES[window.status]}</AlertDescription>
            </Alert>
          )}
          {window?.context?.borrowed && (
            <Alert tone="neutral">
              <AlertDescription>
                Its range is set against sessions of another provider's prices: this feed had fewer than ten sessions of its own
                before it.
              </AlertDescription>
            </Alert>
          )}

          <MarketDayChart detail={detail} windowName={window?.name ?? windowName} />

          {features && features.range_percent !== undefined && (
            <>
              <KpiGrid columns={2}>
                {keyFigures(features, window?.context ?? null).map((figure) => (
                  <KpiTile key={figure.label} label={figure.label} value={figure.value} hint={figure.hint} />
                ))}
              </KpiGrid>
              {reasons.length > 0 && kind && (
                <Disclosure
                  variant="boxed"
                  summary={kind.shape === 'mixed' ? 'Why mixed: what each rule wanted' : `Why ${shapeLabel(kind.shape, kind.direction).toLowerCase()}`}
                  open={whyOpen}
                  onOpenChange={setWhyOpen}
                >
                  <div className="flex flex-col gap-4">
                    {reasons.map((reason) => (
                      <section key={reason.id} className="space-y-2">
                        {reasons.length > 1 && (
                          <h4 className="text-sm font-medium text-foreground">
                            {reason.title}: {reason.held ? 'held' : 'did not hold'}
                          </h4>
                        )}
                        <CheckList label={`The rule of ${reason.title.toLowerCase()}`} checks={reason.checks} />
                      </section>
                    ))}
                    <p className="text-xs text-muted-foreground">
                      The rules are tried in this order: reversal, trend, range. The first whose checks all hold names the shape;
                      none, and the session is mixed. The size is its range against the median of the ten sessions before.
                    </p>
                  </div>
                </Disclosure>
              )}
              <Disclosure variant="boxed" summary="Every figure of the window" open={figuresOpen} onOpenChange={setFiguresOpen}>
                <DescriptionList
                  layout="columns"
                  termWidth="9.5rem"
                  compressed
                  items={otherFigures(features, window?.context ?? null, detail.market_timezone, detail.trading_timezone, detail.previous).map(
                    (figure) => ({
                      term: figure.label,
                      details: (
                        <span>
                          <span className="tabular-nums text-foreground">{figure.value}</span>
                          {figure.hint && <span className="block text-xs text-muted-foreground">{figure.hint}</span>}
                        </span>
                      ),
                    }),
                  )}
                />
              </Disclosure>
            </>
          )}
        </div>
      </Views>

      {window && detail.us !== 'closed' && (
        <DayAlike
          day={detail.day}
          asset={detail.asset}
          windowName={window.name}
          windowLabel={window.label}
          picked={backtests ? picked : []}
          real={backtests && real}
          letters={letters}
          hrefOf={hrefOf}
          days={days}
        />
      )}

      {backtests && (
        <Section
          title={`Backtests on this session${window ? `, ${windowInSentence(window.label)}` : ''}`}
          action={<Switch label="Every configuration" checked={every} onChange={onEvery} />}
          // After the alike sessions' parts, which their query's box holds: the line a Section draws above the next.
          className={window && detail.us !== 'closed' ? 'mt-8 border-t border-border/70 pt-8' : undefined}
        >
          <Views value={detail.day} order={days}>
            <div className="space-y-3">
              {detail.lockbox ? (
                <Alert tone="neutral">
                  <AlertDescription>This session is in the lock box: its results are kept unread until a candidate's final check.</AlertDescription>
                </Alert>
              ) : ranked.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {every ? 'No configuration tested this session.' : 'None of the picked configurations tested this session.'}
                </p>
              ) : (
                <>
                  <Ranking ranked={ranked} letters={letters} />
                  <p className="text-xs text-muted-foreground">
                    A result is the trades bought in the window, compounded, in points of the turbo. Results within 0.05 point
                    share a rank: a best or a worst is named only when one stands apart. One session ranks nothing: read the
                    matrix for what holds over many.
                  </p>
                </>
              )}
              {!detail.lockbox && detail.untested.length > 0 && (
                <p className="text-xs text-muted-foreground">
                  Not tested by {detail.untested.map((entry) => `${entry.name} (${UNTESTED[entry.status ?? ''] ?? 'outside its days'})`).join(', ')}.
                </p>
              )}
            </div>
          </Views>
        </Section>
      )}
      {detail.us !== 'closed' && <DayNotes key={detail.day} day={detail.day} asset={detail.asset} lockbox={detail.lockbox} />}
      <p className="text-xs text-muted-foreground">
        Times are {marketCity}'s, whose clock your market hours follow{detail.trading_timezone !== detail.market_timezone ? `; ${cityOf(detail.trading_timezone)}'s are in the hints` : ''}.
      </p>
    </div>
  )
}

/** A session's panel: what stands under the date, in the sheet or in the page. */
export function DayPanel({
  day,
  asset,
  windowName,
  picked,
  real,
  letters,
  hrefOf,
  onWindow,
  backtests,
}: {
  day: string
  asset: string
  windowName: string
  picked: readonly string[]
  /** Whether the live rules' own rows are shown. */
  real: boolean
  letters: Record<string, string>
  /** The page showing another session, of another index when one is named. */
  hrefOf: (day: string, asset?: string | null) => string
  onWindow: (name: string) => void
  backtests: boolean
}) {
  const [every, setEvery] = useState(false)
  const query = useQuery(marketDayQuery(day, { asset, configurations: picked, every, real }))
  return (
    <QueryState query={query}>
      {(detail) => (
        <Detail
          detail={detail}
          windowName={windowName}
          picked={picked}
          real={real}
          letters={letters}
          hrefOf={hrefOf}
          onWindow={onWindow}
          every={every}
          onEvery={setEvery}
          backtests={backtests}
        />
      )}
    </QueryState>
  )
}
