import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription, Button, Columns, formatMoney, formatNumber, formatPercent, FunnelChart, KpiTile, Panel, QueryState, Section, SignedValue, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow, TextLink, Views } from 'ioiti-ui'
import { useState } from 'react'

import { WeekdayHourHeatmap } from '@/components/charts/Heatmaps'
import { CumulativeProfitChart, DailyProfitChart, DistributionChart, ProfitByGroupChart } from '@/components/charts/PerformanceCharts'
import { api } from '@/lib/api'
import type { BacktestBreakdowns, BacktestFigures, BacktestGroupRow, BacktestRun, BacktestSummary } from '@/lib/types'

import { DAY_KIND_LABELS, DAY_KINDS, dayKindName, dayKindsNote, FORMER_KINDS, SESSION_KINDS } from './dayKinds'
import { curveDays, distribution, FATE_LABEL, RANDOM_VERDICT, randomSentence, randomVerdict, roomSentences, ruleLabel, signalFunnel, tally } from './model'
import { Measure } from './parts'
import { restsOnSentences } from './restsOn'
import { riskNote, riskRows, stressSentences } from './robustness'

/** A finished run's figures at a glance: its result, in money, its trades, per trade, its worst fall, against random. */
export function RunKpis({ summary, settings }: { summary: BacktestSummary; settings: BacktestRun['settings']['settings'] }) {
  const figures = summary.figures
  const money = summary.money
  if (!figures || !money) return null
  const range = figures.total_range
  // Its orders sized to the day's loss, a day's result is what the account did.
  const counted = settings.size_to_day_loss ? 'orders sized to the day’s loss' : 'each trade as the whole stake'
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-3 xl:grid-cols-6">
      <KpiTile
        label={settings.size_to_day_loss ? 'All days, on the account' : 'All days'}
        value={<SignedValue value={figures.total_percent} kind="percent" />}
        hint={range ? `${formatPercent(range.low, true)} to ${formatPercent(range.high, true)} with other days` : counted}
      />
      <KpiTile
        label="In money"
        value={<SignedValue value={money.profit_loss} kind="money" />}
        hint={`${formatMoney(money.capital, 'EUR')} to ${formatMoney(money.final, 'EUR')} (${formatPercent(money.return_percent, true)})`}
      />
      <KpiTile
        label="Trades"
        value={formatNumber(figures.trades)}
        hint={`${formatPercent(figures.win_rate, false, 0)} won, on ${figures.days_with_an_entry} of ${figures.days} days`}
      />
      <KpiTile label="Per trade" value={<SignedValue value={figures.expectancy} kind="percent" />} hint={`won ${formatPercent(figures.average_win, true)}, lost ${formatPercent(figures.average_loss, true)}`} />
      <KpiTile label="Worst drawdown" value={<SignedValue value={figures.worst_drawdown} kind="percent" />} hint={`${formatMoney(money.worst_drawdown, 'EUR')} of the account`} />
      <KpiTile
        label="Beats random"
        value={summary.against_random ? formatPercent(summary.against_random.beaten, false, 0) : '-'}
        hint={summary.against_random ? `of ${summary.against_random.repetitions} runs at random` : 'not asked'}
      />
    </div>
  )
}

/**
 * What the total of a run is worth: where it stands among entries taken at
 * random on the same recorded turbos, what a trade brings, how much the total
 * owes to the days there were, and what the trades say of a stop and a target.
 */
export function TrustPanel({ runId, summary }: { runId: string; summary: BacktestSummary }) {
  const figures = summary.figures as BacktestFigures
  const found = summary.against_random
  const baselineQuery = useQuery({
    queryKey: ['backtest-baseline', runId],
    queryFn: () => api.backtestBaseline(runId),
    enabled: Boolean(found),
    staleTime: Infinity,
  })
  const totals = baselineQuery.data && 'totals' in baselineQuery.data ? baselineQuery.data.totals : []
  const range = figures.total_range
  const room = roomSentences(figures)
  const risk = figures.risk
  const note = risk ? riskNote(risk, figures.days) : null
  const otherwise = summary.stress ? stressSentences(summary.stress) : []
  return (
    <Panel
      title="How far to trust these figures"
      description="WATA's exits decide much of a trade. A total says something of the entries only where random ones do worse."
    >
      <div className="grid gap-8 lg:grid-cols-2">
        <div className="min-w-0">
          <Section title="Against random entries">
            {found ? (
              <div className="flex flex-col gap-3">
                <p>
                  <span className="text-2xl font-semibold tabular-nums">{formatPercent(found.beaten, false, 0)}</span>{' '}
                  <span className="text-sm text-muted-foreground">of the random runs did worse than this one</span>
                </p>
                <p className="text-sm">{RANDOM_VERDICT[randomVerdict(found.beaten)]}</p>
                {totals.length > 0 && (
                  <DistributionChart bins={distribution(totals, figures.total_percent)} counted="Random runs" own={figures.total_percent} ownLabel="This run" />
                )}
                <p className="text-xs leading-relaxed text-muted-foreground">
                  {randomSentence(found)} A random entry is ended by WATA&apos;s rules only: no signal closes it.
                </p>
              </div>
            ) : (
              <p className="text-sm text-muted-foreground">
                Nothing to compare with: no entry was asked for on the days traded, or the random entries were left out of this run.
              </p>
            )}
          </Section>
          {risk && (
            <Section title="Risk, day by day">
              <dl className="flex flex-col gap-1.5">
                {riskRows(risk).map((row) => (
                  <Measure key={row.label} label={row.label}>
                    {row.value}
                  </Measure>
                ))}
              </dl>
              {note && <p className="mt-2 text-xs text-muted-foreground">{note}</p>}
            </Section>
          )}
          {summary.rests_on && (
            <Section title="Beyond the recorded quotes">
              <ul className="flex flex-col gap-1.5 text-sm leading-relaxed">
                {restsOnSentences(summary.rests_on).map((sentence) => (
                  <li key={sentence}>{sentence}</li>
                ))}
              </ul>
              <p className="mt-2 text-xs text-muted-foreground">
                When Saxo sent nothing for a turbo, a trade is priced as WATA would have been served: sold once it was quoted again, from
                the index on a quote frozen for over two minutes, at nothing once the index reached its knock-out level.
              </p>
            </Section>
          )}
        </div>

        <div className="min-w-0">
          <Section title="Per trade">
            <dl className="flex flex-col gap-1.5">
              <Measure label="On average, wins and losses together">
                <SignedValue value={figures.expectancy} kind="percent" />
              </Measure>
              <Measure label="Average win, average loss">
                {formatPercent(figures.average_win, true)}, {formatPercent(figures.average_loss, true)}
              </Measure>
              <Measure label="Won for 1 lost">
                {figures.profit_factor === null ? (figures.trades > 0 ? 'no loss' : '-') : formatNumber(figures.profit_factor, 2)}
              </Measure>
              <Measure label="Most trades lost in a row">{formatNumber(figures.longest_losing_streak)}</Measure>
              <Measure label="Days won, days lost">
                {formatNumber(figures.winning_days)}, {formatNumber(figures.losing_days)}
              </Measure>
              <Measure label="A day in the middle, and how far days spread">
                {formatPercent(figures.median_day, true)}, ±{formatNumber(figures.day_spread, 2)}
              </Measure>
            </dl>
          </Section>

          <Section title="The total with other days of the same kind">
            {range ? (
              <p className="text-sm leading-relaxed">
                Drawing {figures.days} days again from the ones traded, {range.level} totals in 100 fall between{' '}
                <SignedValue value={range.low} kind="percent" /> and <SignedValue value={range.high} kind="percent" />.{' '}
                {formatPercent(range.losing_share, false, 0)} of the draws end in a loss.{' '}
                <span className="text-muted-foreground">It knows nothing of days unlike any of these.</span>
              </p>
            ) : (
              <p className="text-sm text-muted-foreground">Too few days to draw a range from.</p>
            )}
            {otherwise.map((sentence) => (
              <p key={sentence} className="mt-2 text-sm leading-relaxed">
                {sentence}
              </p>
            ))}
          </Section>

          <Section title="Room for a stop and a target">
            {room.length > 0 ? (
              <ul className="flex flex-col gap-1.5 text-sm leading-relaxed">
                {room.map((sentence) => (
                  <li key={sentence}>{sentence}</li>
                ))}
              </ul>
            ) : (
              <p className="text-sm text-muted-foreground">No trade to read it from.</p>
            )}
          </Section>
        </div>
      </div>
    </Panel>
  )
}

/** The run's days one after the other, in percent (each trade as the whole stake) or in money. */
export function CurvesPanel({ summary }: { summary: BacktestSummary }) {
  const [unit, setUnit] = useState<'percent' | 'money'>('money')
  const curve = summary.curve ?? []
  const capital = summary.money?.capital ?? 0
  const days = curveDays(curve, unit, capital)
  return (
    <Panel
      expandable
      title="Day after day"
      description={
        unit === 'percent'
          ? 'Each day as WATA counts it: its trades one after the other, each on the whole stake.'
          : 'The account: what each order bought with what it held, and what each sale gave.'
      }
      action={
        <div className="flex gap-1" role="group" aria-label="Shown in">
          {(['money', 'percent'] as const).map((choice) => (
            <Button key={choice} size="sm" variant={choice === unit ? 'primary' : 'outline'} aria-pressed={choice === unit} onClick={() => setUnit(choice)}>
              {choice === 'money' ? 'Money' : 'Percent'}
            </Button>
          ))}
        </div>
      }
    >
      {days.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">No day traded.</p>
      ) : (
        <Columns>
          <CumulativeProfitChart days={days} unit={unit} />
          <DailyProfitChart days={days} unit={unit} beside />
        </Columns>
      )}
    </Panel>
  )
}

function Tally({ title, counts, label }: { title: string; counts: Record<string, number> | undefined; label: (name: string) => string }) {
  const rows = tally(counts)
  return (
    <div className="min-w-0">
      <Section title={title}>
        {rows.length === 0 ? (
          <p className="text-sm text-muted-foreground">None.</p>
        ) : (
          <ul className="flex flex-col gap-1.5">
            {rows.map((row) => (
              <li key={row.name} className="flex items-center gap-3 text-sm">
                <span className="min-w-0 flex-1 truncate">{label(row.name)}</span>
                <span className="w-24 shrink-0">
                  <span className="block h-1.5 rounded-full bg-foreground/15">
                    <span className="block h-1.5 rounded-full bg-foreground/60" style={{ width: `${Math.max(row.share * 100, 2)}%` }} />
                  </span>
                </span>
                <span className="w-10 shrink-0 text-right tabular-nums">{row.count}</span>
              </li>
            ))}
          </ul>
        )}
      </Section>
    </div>
  )
}

/** What became of the signals, what refused the entries, what made them fail, and what sold the positions. */
export function WhyPanel({ summary }: { summary: BacktestSummary }) {
  const signals = summary.signals
  const funnel = signalFunnel(summary)
  return (
    <Panel title="Why" description="Every signal of the period and what became of it, as the trader decided; every position and what sold it.">
      {funnel && (
        <Section title="Where the entry signals went" className="mb-8 max-w-2xl">
          <FunnelChart
            stages={funnel}
            formatValue={(value) => formatNumber(value)}
            summaryLabel={funnel[funnel.length - 1].label === 'Won' ? 'of the entry signals won' : 'of the entry signals bought'}
            noun="Signals"
            aria-label="Where the run's entry signals went, stage by stage"
          />
        </Section>
      )}
      <div className="grid gap-8 md:grid-cols-2 xl:grid-cols-4">
        <Tally title="Signals" counts={signals?.by_fate} label={(name) => FATE_LABEL[name as keyof typeof FATE_LABEL] ?? name} />
        <Tally title="Entries refused" counts={signals?.refusals} label={ruleLabel} />
        <Tally title="Entries with no turbo, or failed" counts={signals?.failures} label={ruleLabel} />
        <Tally title="What sold the positions" counts={summary.figures?.exits} label={(name) => name} />
      </div>
    </Panel>
  )
}

type Dimension = Exclude<keyof BacktestBreakdowns['groups'], 'weekday_hour'>

/** The two at once: a heatmap rather than bars and a table. */
const WEEKDAY_HOUR = 'weekday_hour'

const DIMENSIONS: { id: Dimension; label: string; key: string; name?: (value: string | number | null) => string }[] = [
  { id: 'hour', label: 'Hour of entry', key: 'hour', name: (value) => `${String(value).padStart(2, '0')}:00` },
  { id: 'weekday', label: 'Weekday', key: 'weekday' },
  { id: 'direction', label: 'Direction', key: 'direction' },
  { id: 'exit', label: 'Sold on', key: 'exit' },
  { id: 'confidence', label: 'Confidence', key: 'confidence' },
  { id: 'holding', label: 'Held for', key: 'holding' },
  { id: 'turbo_price', label: 'Turbo price', key: 'price' },
  { id: 'issuer', label: 'Issuer', key: 'issuer' },
  { id: 'session_part', label: 'Against the US open', key: 'group' },
  // The kind of day: its session's shape, size and gap in the Market days page's words (a run made before v0.110.0
  // has the groups of its own rules, offered while it has them), its US open, its news.
  ...DAY_KINDS.map((kind) => ({ id: kind, label: DAY_KIND_LABELS[kind], key: 'group', name: dayKindName })),
]

/** The trades of a run by what could explain them, with the figures of the Exits page. */
export function BreakdownsPanel({ runId }: { runId: string }) {
  const [choice, setChoice] = useState<Dimension | typeof WEEKDAY_HOUR>('hour')
  const dimension: Dimension = choice === WEEKDAY_HOUR ? 'hour' : choice
  const breakdownsQuery = useQuery({
    queryKey: ['backtest-breakdowns', runId],
    queryFn: () => api.backtestBreakdowns(runId),
    staleTime: Infinity,
  })
  const breakdowns = breakdownsQuery.data
  const chosen = DIMENSIONS.find((candidate) => candidate.id === dimension) ?? DIMENSIONS[0]
  const groups = (breakdowns?.groups[dimension] ?? []).filter((group) => group.trade_count > 0 || dimension === 'hour')
  const choices = DIMENSIONS.filter((candidate) => breakdowns?.groups[candidate.id]).flatMap((candidate) =>
    candidate.id === 'weekday' && breakdowns?.groups.weekday_hour
      ? [candidate, { id: WEEKDAY_HOUR, label: 'Weekday and hour' } as const]
      : [candidate],
  )
  const nameOf = (group: BacktestGroupRow) => {
    const value = group[chosen.key] as string | number | null
    return chosen.name ? chosen.name(value) : String(value)
  }
  // Under a split by the session's type, or by a former run's own groups: where those come from.
  const note =
    breakdowns && ([...SESSION_KINDS, ...FORMER_KINDS] as string[]).includes(dimension)
      ? dayKindsNote(breakdowns.day_kinds, FORMER_KINDS.some((kind) => breakdowns.groups[kind]))
      : null
  return (
    <Panel
      expandable
      title="Where the result comes from"
      description="The trades by the hour and the weekday they were bought (and both at once), their direction, what sold them, their confidence, how long they were held, the turbo's price and its issuer; by their place against the US open and the kind of day they were made on (its session's shape, size and opening gap as the Market days page types it, its US open, its macro news)."
    >
      <QueryState query={breakdownsQuery}>
        {(breakdowns) => (
          <div className="flex flex-col gap-5">
            <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Trades grouped by">
              {choices.map((candidate) => (
                <Button
                  key={candidate.id}
                  variant={candidate.id === choice ? 'primary' : 'outline'}
                  size="sm"
                  aria-pressed={candidate.id === choice}
                  onClick={() => setChoice(candidate.id)}
                >
                  {candidate.label}
                </Button>
              ))}
            </div>
            {/* Each grouping comes from the side of its button, the box gliding to its height: an hour has more rows than a direction. */}
            <Views value={choice} order={choices.map((candidate) => candidate.id)}>
              {choice === WEEKDAY_HOUR ? (
                <WeekdayHourHeatmap
                  rows={breakdowns.groups.weekday_hour ?? []}
                  label="Profit and loss of the run's trades by weekday and hour of entry"
                />
              ) : groups.every((group) => group.trade_count === 0) ? (
                <p className="py-6 text-center text-sm text-muted-foreground">No trade to group.</p>
              ) : (
                <div className="flex flex-col gap-5">
                  <ProfitByGroupChart
                    groups={groups.map((group) => ({ ...group, profit_loss: group.profit_loss, trade_count: group.trade_count, win_rate: group.win_rate }))}
                    label={nameOf}
                    unit="money"
                    more={(group) => [{ label: 'Per trade', value: formatPercent(group.average_percent, true) }]}
                  />
                  <Table density="compact">
                    <TableHead>
                      <TableRow>
                        <TableHeaderCell scope="col">{chosen.label}</TableHeaderCell>
                        <TableHeaderCell numeric scope="col">Trades</TableHeaderCell>
                        <TableHeaderCell numeric scope="col">Winning</TableHeaderCell>
                        <TableHeaderCell numeric scope="col">Per trade</TableHeaderCell>
                        <TableHeaderCell numeric scope="col">Best level, on average</TableHeaderCell>
                        <TableHeaderCell numeric scope="col">In money</TableHeaderCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {groups.map((group) => (
                        <TableRow key={nameOf(group)}>
                          <TableHeaderCell scope="row" className="py-2.5 font-normal">{nameOf(group)}</TableHeaderCell>
                          <TableCell numeric>{formatNumber(group.trade_count)}</TableCell>
                          <TableCell numeric>{formatPercent(group.win_rate, false, 0)}</TableCell>
                          <TableCell className="text-right">
                            <SignedValue value={group.average_percent} kind="percent" />
                          </TableCell>
                          <TableCell numeric>{formatPercent(group.average_best_percent, true)}</TableCell>
                          <TableCell className="text-right">
                            <SignedValue value={group.profit_loss} kind="money" />
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                  {note &&
                    (note.tone === 'warning' ? (
                      <Alert tone="warning">
                        <AlertDescription>
                          {note.text} <TextLink href="/market-days">Market days</TextLink>
                        </AlertDescription>
                      </Alert>
                    ) : (
                      <p className="text-sm text-muted-foreground">
                        {note.text} <TextLink href="/market-days">Market days</TextLink>
                      </p>
                    ))}
                  <p className="text-xs text-muted-foreground">
                    Given back from the best level seen to the sale: {formatPercent(breakdowns.given_back.average_given_back, false)} on average;{' '}
                    {breakdowns.given_back.turned_negative_count} trade{breakdowns.given_back.turned_negative_count === 1 ? '' : 's'} (
                    {formatPercent(breakdowns.given_back.turned_negative_percent, false, 0)}) were in profit and closed at a loss.
                  </p>
                </div>
              )}
            </Views>
          </div>
        )}
      </QueryState>
    </Panel>
  )
}
