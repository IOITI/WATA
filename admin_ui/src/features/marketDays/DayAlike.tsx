// What a session looked like after its first 30 and 60 minutes, with how the sessions that looked so ended, and the
// sessions that look like it (GET /api/market-days/days/{day}/alike), through the window the panel shows. Counts and
// a handful of sessions, said as such: a look decides nothing, and nothing is tested on twins. What another session or
// another choice changes goes from the one to the other, under a title that stays.

import { useQuery } from '@tanstack/react-query'
import {
  Badge,
  Hint,
  QueryState,
  Section,
  SegmentedControl,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
  Views,
} from 'ioiti-ui'
import type { StatusTone } from 'ioiti-ui'
import { useState } from 'react'

import type { MarketDayAlike, MarketDayDimension, MarketDayEarly, MarketDaySkill, MarketDayTwin, MarketDayTwinWay } from '@/lib/types'

import {
  CLOSENESS_LABELS,
  dayLabel,
  DIMENSION_LABELS,
  DIMENSION_NOTES,
  earlyTitle,
  endedSentence,
  endingsSentence,
  noTwinSentence,
  referenceSentence,
  resultLine,
  SKILL_LABELS,
  skillSentence,
  standingSentence,
  TWIN_WAY_LABELS,
  twinMeanLine,
  twinSentence,
  twinWayNote,
  typeLabel,
  windowInSentence,
} from './marketDays'
import { marketDayAlikeQuery } from './marketDaysQuery'

const DIMENSIONS: readonly MarketDayDimension[] = ['size', 'shape', 'direction']
const WAYS: readonly MarketDayTwinWay[] = ['whole', 'start']
// A verdict's tone, always beside its words.
const SKILL_TONES: Record<MarketDaySkill['verdict'], StatusTone> = {
  better: 'success',
  no_better: 'neutral',
  worse: 'warning',
  too_few: 'neutral',
}

/** The views of a part, a choice of its own on each of the sessions beside one another. */
function viewsOf(days: readonly string[], choices: readonly (string | number)[]): string[] {
  return days.flatMap((day) => choices.map((choice) => `${day} ${choice}`))
}

function FirstMinutes({ alike, label, days }: { alike: MarketDayAlike; label: string; days: readonly string[] }) {
  // The latest look first: an hour says more than half of one.
  const [asked, setAsked] = useState<number | null>(null)
  const shown: MarketDayEarly | undefined = alike.early.find((each) => each.minutes === asked) ?? alike.early[alike.early.length - 1]
  // Too few guesses for every line: said once under them, not three times.
  const unjudged = shown ? DIMENSIONS.filter((dimension) => shown.skill[dimension].verdict === 'too_few') : []
  const allUnjudged = unjudged.length === DIMENSIONS.length
  return (
    <Section
      title={`After its first minutes, ${windowInSentence(label)}`}
      action={
        alike.early.length > 1 && shown ? (
          <SegmentedControl
            label="Minutes into the window"
            size="sm"
            value={String(shown.minutes)}
            onChange={(minutes) => setAsked(Number(minutes))}
            options={alike.early.map((each) => ({ value: String(each.minutes), label: `${each.minutes} min` }))}
          />
        ) : undefined
      }
    >
      <div className="space-y-3">
        <Views value={`${alike.day} ${shown?.minutes ?? 0}`} order={viewsOf(days, alike.early.map((each) => each.minutes))}>
          {!shown ? (
            <p className="text-sm text-muted-foreground">
              No look at its first minutes: it needs the bars of its first 30 minutes, and five complete sessions before it to set
              their range against.
            </p>
          ) : (
            <div className="space-y-3">
              <p className="text-sm text-foreground">
                {earlyTitle(shown)}.{' '}
                <span className="text-muted-foreground">
                  {endedSentence(shown.final) ?? 'It is not over: how it ends is not known yet.'}
                </span>
              </p>
              <ul className="space-y-3" aria-label={`How the sessions that looked the same after ${shown.minutes} minutes ended`}>
                {DIMENSIONS.map((dimension) => (
                  <li key={dimension} className="space-y-1 text-sm">
                    <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
                      <Hint content={DIMENSION_NOTES[dimension]}>
                        <span className="font-medium text-foreground">{DIMENSION_LABELS[dimension]}</span>
                      </Hint>
                      {!allUnjudged && (
                        <Badge tone={SKILL_TONES[shown.skill[dimension].verdict]} variant="outline">
                          {SKILL_LABELS[shown.skill[dimension].verdict]}
                        </Badge>
                      )}
                    </p>
                    <p className="text-foreground">{endingsSentence(dimension, shown.endings[dimension], shown.minutes)}</p>
                    {!allUnjudged && <p className="text-xs text-muted-foreground">{skillSentence(shown.skill[dimension])}</p>}
                  </li>
                ))}
              </ul>
              {allUnjudged && (
                <p className="text-sm text-muted-foreground">
                  {skillSentence(shown.skill[DIMENSIONS.reduce((most, each) => (shown.skill[each].guesses > shown.skill[most].guesses ? each : most))])} Until
                  then these are counts to read, not a guess to lean on.
                </p>
              )}
            </div>
          )}
        </Views>
        <p className="text-xs text-muted-foreground">
          The look is the type's own rules on the first minutes, its size set against the same minutes of the ten sessions
          before. {referenceSentence(alike.reference)} A look decides nothing: no rule reads it.
        </p>
      </div>
    </Section>
  )
}

function TwinRow({
  twin,
  alike,
  letters,
  hrefOf,
}: {
  twin: MarketDayTwin
  alike: MarketDayAlike
  letters: Record<string, string>
  hrefOf: (day: string, asset?: string | null) => string
}) {
  const kind = typeLabel(twin)
  return (
    <TableRow>
      <TableCell>
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <TextLink href={hrefOf(twin.day, twin.asset)}>{dayLabel(twin.day, false)}</TextLink>
          {twin.borrowed && (
            <Hint content={`Read on ${twin.asset ?? "another provider's prices of the index"}, from before this feed's first session`}>
              <Badge tone="neutral" variant="outline">
                Other prices
              </Badge>
            </Hint>
          )}
        </span>
        <span className="block text-xs text-muted-foreground">{twinSentence(twin)}</span>
      </TableCell>
      <TableCell className="whitespace-nowrap">
        <Hint content={standingSentence(twin.standing)}>
          <span>{twin.closeness ? CLOSENESS_LABELS[twin.closeness] : 'Not close'}</span>
        </Hint>
      </TableCell>
      <TableCell className="sm:whitespace-nowrap">{kind ?? '—'}</TableCell>
      {alike.rows.length > 0 && (
        <TableCell>
          {twin.lockbox ? (
            <span className="text-muted-foreground">In the lock box</span>
          ) : Object.keys(twin.results).length === 0 ? (
            <span className="text-muted-foreground">Not tested</span>
          ) : (
            <span className="flex flex-wrap gap-x-3 gap-y-1">
              {alike.rows
                .filter((row) => twin.results[row.id])
                .map((row) => (
                  <Hint key={row.id} content={`${row.name}: ${resultLine(twin.results[row.id])}`}>
                    <span className="whitespace-nowrap">
                      <span className="font-mono text-xs text-muted-foreground">{letters[row.id] ?? '?'}</span>{' '}
                      <SignedValue value={twin.results[row.id].percent} kind="percent" />
                    </span>
                  </Hint>
                ))}
            </span>
          )}
        </TableCell>
      )}
    </TableRow>
  )
}

function Twins({
  alike,
  letters,
  hrefOf,
  days,
}: {
  alike: MarketDayAlike
  letters: Record<string, string>
  hrefOf: (day: string, asset?: string | null) => string
  days: readonly string[]
}) {
  // A session still under way can only be compared by how it started.
  const [asked, setAsked] = useState<MarketDayTwinWay | null>(null)
  const way: MarketDayTwinWay = asked ?? (alike.twins.whole.known || !alike.twins.start.known ? 'whole' : 'start')
  const found = alike.twins[way]
  const none = noTwinSentence(found)
  const averaged = alike.rows.filter((row) => found.means[row.id]?.mean !== null && found.means[row.id]?.mean !== undefined)
  return (
    <Section
      title="Sessions like this one"
      action={
        <SegmentedControl
          label="What the sessions are alike by"
          size="sm"
          value={way}
          onChange={setAsked}
          options={WAYS.map((each) => ({ value: each, label: TWIN_WAY_LABELS[each] }))}
        />
      }
    >
      <div className="space-y-3">
        <Views value={`${alike.day} ${way}`} order={viewsOf(days, WAYS)}>
          <div className="space-y-3">
            <p className="text-xs text-muted-foreground">{twinWayNote(way, found.minutes)}</p>
            {none ? (
              <p className="text-sm text-muted-foreground">{none}</p>
            ) : (
              <>
                <Table aria-label={`The sessions most like this one, by ${TWIN_WAY_LABELS[way].toLowerCase()}`} density="compact">
                  <TableHead>
                    <TableRow>
                      <TableHeaderCell>Session</TableHeaderCell>
                      <TableHeaderCell className="whitespace-nowrap">How close</TableHeaderCell>
                      <TableHeaderCell>{way === 'start' ? 'It ended' : 'Type'}</TableHeaderCell>
                      {alike.rows.length > 0 && (
                        <TableHeaderCell>{way === 'start' ? `Results after ${found.minutes ?? 60} min` : 'Results'}</TableHeaderCell>
                      )}
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {found.twins.map((twin) => (
                      <TwinRow key={twin.day} twin={twin} alike={alike} letters={letters} hrefOf={hrefOf} />
                    ))}
                  </TableBody>
                </Table>
                {averaged.length > 0 && (
                  <p className="text-sm text-muted-foreground">
                    Over these {found.twins.length}: {averaged.map((row) => `${letters[row.id] ?? '?'} ${twinMeanLine(found.means[row.id], found.twins.length)}`).join(' · ')}.
                  </p>
                )}
              </>
            )}
          </div>
        </Views>
        <p className="text-xs text-muted-foreground">
          The {alike.most} nearest of {found.compared} sessions compared, those that are close at all: where a distance stands
          among all pairs of sessions says how close. A handful of sessions chosen for looking alike is an illustration,
          never a sample: nothing is tested on them, and a mean is given only for a row that tested all {alike.most}.
        </p>
      </div>
    </Section>
  )
}

/** The two parts of a session's panel that read the longer history, through one window. */
export function DayAlike({
  day,
  asset,
  windowName,
  windowLabel,
  picked,
  real,
  letters,
  hrefOf,
  days,
}: {
  day: string
  asset: string
  windowName: string
  windowLabel: string
  picked: readonly string[]
  real: boolean
  letters: Record<string, string>
  hrefOf: (day: string, asset?: string | null) => string
  /** The session with those beside it, in their order. */
  days: readonly string[]
}) {
  const query = useQuery(marketDayAlikeQuery(day, { asset, window: windowName, configurations: picked, real }))
  return (
    <QueryState query={query}>
      {(alike) => (
        <>
          <FirstMinutes alike={alike} label={windowLabel} days={days} />
          <Twins alike={alike} letters={letters} hrefOf={hrefOf} days={days} />
        </>
      )}
    </QueryState>
  )
}
