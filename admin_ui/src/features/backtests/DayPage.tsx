import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  ButtonLink,
  ChartGroup,
  cn,
  Columns,
  formatDay,
  formatMoney,
  formatNumber,
  formatPercent,
  formatTime,
  Hint,
  isPlainClick,
  landOn,
  PageHeader,
  Panel,
  Playback,
  QueryState,
  Section,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from 'ioiti-ui'
import { CandlestickChart } from 'ioiti-ui/candles'
import { ChevronLeft, ChevronRight, Sparkles } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { MouseEvent } from 'react'
import { useParams, useSearchParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { ActionBadge } from '@/components/status'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { NEW, withAgent } from '@/features/agent/model'
import { useSession } from '@/features/auth/auth-context'
import { rangeChart, timeChart } from '@/features/prices/chartModel'
import type { ChartModel } from '@/features/prices/chartModel'
import { canvasFile } from '@/features/prices/chartSnapshot'
import type { ChartSnapshot } from '@/features/prices/chartSnapshot'
import { timeframeOf } from '@/features/ta/engine/timeframes'
import { barsLabel } from '@/features/ta/signals/ruleModel'
import { api, isNotFound } from '@/lib/api'
import type { BacktestChart, BacktestRun, BacktestSignal, BacktestTrade } from '@/lib/types'

import { dayPlayed, signalMarkers, tradeFocus, tradeMarkers } from './dayChart'
import { assetLabel, dayStatusLabel, heldFor, RUN_NOT_FOUND } from './model'
import { limitSaid } from './ownRules'
import { runParents } from './paperModel'
import { BacktestsDisabled, Measure } from './parts'
import { SignalsTable, TradesTable } from './runTables'
import { exitSettings, tradeLevels, tradeLines } from './tradeChart'

// Vela, loaded with the day of a run that has a script of WATA's alone.
const RunDayChart = lazy(() => import('@/features/ta/chart/RunDayChart').then((module) => ({ default: module.RunDayChart })))

/** The runs whose signals a script of WATA's made: a Pine run, and those of a rule (paper trading). */
const SCRIPTED: readonly string[] = ['pine', 'ta_signals']

function assetRef(chart: BacktestChart): string {
  return `${chart.asset.provider}/${chart.asset.key}`
}

/** The chart of the strategy's asset on a day, as the strategy read it: its time bars, or its range bars. */
function useDayChart(chart: BacktestChart | undefined, day: string) {
  return useQuery({
    queryKey: ['backtest-day-chart', chart ? assetRef(chart) : null, chart?.side, chart ? barsLabel(chart.bars) : null, day],
    enabled: Boolean(chart),
    staleTime: 10 * 60_000,
    queryFn: async (): Promise<ChartModel> => {
      const bars = chart!.bars
      const period = { from: day, to: day }
      if (bars.type === 'range') {
        return rangeChart(await api.assetRangeBars(assetRef(chart!), period, { side: chart!.side, size: null, under: null, ticks: bars.ticks }))
      }
      const interval = timeframeOf(bars.timeframe)?.seconds ?? 60
      return timeChart({ prices: await api.assetBars(assetRef(chart!), period, interval), index: null }, chart!.side)
    },
  })
}

/** What sold a trade, in a few words. */
function soldBy(trade: BacktestTrade, closer: BacktestSignal | undefined): string {
  if (trade.exit.kind === 'knocked_out') return 'the knock-out: its quotes stopped'
  const signal = !closer
    ? null
    : closer.source === 'schedule'
      ? `#${closer.id}, the close of the day`
      : closer.action === 'long' || closer.action === 'short'
        ? `#${closer.id}, a ${closer.action} entry`
        : `#${closer.id}, ${closer.action ?? 'a close'}`
  if (trade.exit.kind === 'no_quote') return `${signal ?? 'the end of the day'}, at its last bid: it had no quote left`
  if (trade.exit.kind !== 'explicit') return 'the position monitor'
  return signal ?? 'a signal'
}

/** One trade on the chart of the turbo it bought, with the levels that could have sold it, and all it was made of. */
function TradeDetail({ run, trade, day, signals }: { run: BacktestRun; trade: BacktestTrade; day: string; signals: BacktestSignal[] }) {
  const { timezone } = useSession()
  const settings = useMemo(() => exitSettings(run.settings.settings), [run.settings.settings])
  const turboRef = `saxo/${trade.turbo.instrument_id}`
  const linked = trade.turbo.instrument_id > 0
  const chartQuery = useQuery({
    queryKey: ['backtest-trade-chart', turboRef, assetRef(run.request.chart), day],
    enabled: linked,
    staleTime: 10 * 60_000,
    queryFn: async () => {
      const period = { from: day, to: day }
      const [prices, index] = await Promise.all([
        api.assetBars(turboRef, period, 10),
        api.assetBars(assetRef(run.request.chart), period, 10).catch(() => null),
      ])
      return timeChart({ prices, index }, 'bid')
    },
  })
  const chart = chartQuery.data
  const lines = useMemo(() => (chart ? tradeLines(trade, chart.bars, settings) : []), [chart, trade, settings])
  const markers = useMemo(() => tradeMarkers([trade], true), [trade])
  const levels = tradeLevels(trade, settings)
  const opener = signals.find((signal) => signal.id === trade.signal_id)
  const closer = signals.find((signal) => signal.id === trade.exit.signal_id)
  const candidates = trade.entry.candidates

  return (
    <Panel
      title={`Trade #${trade.id}: ${trade.direction} on ${trade.turbo.symbol ?? trade.turbo.instrument_id}`}
      description={trade.turbo.description ?? undefined}
    >
      <div className="flex flex-col gap-6">
        <Columns layout="thirds">
          <dl className="flex flex-col gap-1.5">
            <Measure label="Turbo">
              {trade.turbo.symbol} · {trade.turbo.issuer}
            </Measure>
            <Measure label="Knock-out level">{formatNumber(trade.turbo.barrier)}</Measure>
            <Measure label="Bought">
              {formatTime(trade.entry.filled_at, timezone)}, {formatNumber(trade.units)} at {trade.entry.price}
            </Measure>
            <Measure label="Cost">{formatMoney(trade.cost, 'EUR')}</Measure>
            {trade.parts ? (
              trade.parts.map((part, index) => (
                <Measure key={part.filled_at} label={index === 0 ? 'Sold first' : 'Sold then'}>
                  {formatTime(part.filled_at, timezone)}, {formatNumber(part.units)} at {part.bid} ({formatPercent(part.performance_percent, true)})
                </Measure>
              ))
            ) : (
              <Measure label="Sold">
                {formatTime(trade.exit.filled_at, timezone)} at {trade.exit.bid}
              </Measure>
            )}
            <Measure label="Held">{heldFor(trade.holding_seconds)}</Measure>
          </dl>
          <dl className="flex flex-col gap-1.5">
            <Measure label="Result">
              <SignedValue value={trade.performance_percent} kind="percent" />
            </Measure>
            <Measure label="In money">
              <SignedValue value={trade.profit_loss} kind="money" />
            </Measure>
            <Measure label="Best, worst">
              {formatPercent(trade.max_performance_percent, true)}, {formatPercent(trade.min_performance_percent, true)}
            </Measure>
            <Measure label="Sold on">
              {trade.parts && <><Hint content={trade.parts[0].reason} wrap><span>{trade.parts[0].group}</span></Hint>, then </>}
              <span title={trade.exit.reason}>{trade.exit.group}</span>
            </Measure>
            <Measure label="Size">
              {formatPercent(trade.scale_percent, false, 1)} of what an order may use{run.settings.settings.size_to_day_loss ? ' before the day’s limit' : ''}
              {trade.confidence !== null ? `, confidence ${trade.confidence}` : ''}
            </Measure>
            <Measure label="The day before it">{formatPercent(trade.day_percent_before, true)}</Measure>
          </dl>
          <dl className="flex flex-col gap-1.5">
            {levels.map((level) => (
              <Measure key={level.id} label={level.label}>
                {level.price.toFixed(3)}
              </Measure>
            ))}
            {settings.trailing_enabled && (
              <Measure label="Trailing stop">
                armed at +{settings.trailing_activation_percent} %, sells {settings.trailing_drawdown_percent} points under the best
              </Measure>
            )}
            <Measure label="Asset at entry, at exit">
              {trade.entry.asset_price ?? '-'}, {trade.exit.asset_price ?? '-'}
            </Measure>
          </dl>
        </Columns>

        {trade.entry.limit && (
          <p className="text-sm">
            {limitSaid(trade.entry.limit)}. <span className="text-muted-foreground">A model: WATA has never sent a limit.</span>
          </p>
        )}

        {trade.notes.length > 0 && (
          <Alert tone="warning">
            <AlertDescription>
              <ul className="list-disc pl-4">
                {trade.notes.map((note) => (
                  <li key={note}>{note}</li>
                ))}
              </ul>
            </AlertDescription>
          </Alert>
        )}

        {linked ? (
          <QueryState query={chartQuery}>
            {(chart) => (
              <div className="flex flex-col gap-2">
                <CandlestickChart
                  data={chart.candles}
                  timeZone={chart.timeZone}
                  decimals={chart.decimals}
                  showVolume={false}
                  markers={markers}
                  lines={lines}
                  pane={chart.index}
                  view={`${chart.key}|${trade.id}`}
                  focus={tradeFocus(trade, 300)}
                  height={416}
                  aria-label={`The bid of ${trade.turbo.symbol ?? 'the turbo'}, with ${assetLabel(run.request.chart.asset)} below`}
                />
                <p className="text-xs text-muted-foreground">
                  Its bid every ten seconds as the price recorder kept it. The solid line is the price paid, the dashed ones the
                  stop-loss{settings.first_target_percent > 0 ? ', the first target, the stop of the rest once it moved' : ''} and the
                  day&apos;s target (and the take-profit when it is near)
                  {settings.trailing_enabled ? ', the one that climbs in steps the trailing stop' : ''}. Below, the strategy&apos;s asset.
                </p>
              </div>
            )}
          </QueryState>
        ) : (
          <p className="text-sm text-muted-foreground">
            {run.turbos === 'modelled'
              ? 'A turbo made up from the index: no recorded price of it to draw. Its price was the index’s distance to its level, which the day’s chart shows.'
              : 'This turbo came from files without the recorder’s ids: no chart of it here.'}
          </p>
        )}

        <Columns>
          <div className="min-w-0">
            <Section title="The turbos the trader looked at">
              <div className="space-y-2">
                {candidates.length === 0 ? (
                  <p className="text-sm text-muted-foreground">-</p>
                ) : (
                  <Table density="compact">
                    <TableHead>
                      <TableRow>
                        <TableHeaderCell scope="col" className="py-1.5 pr-3">Turbo</TableHeaderCell>
                        <TableHeaderCell numeric scope="col" className="py-1.5 pr-3">Knock-out</TableHeaderCell>
                        <TableHeaderCell numeric scope="col" className="py-1.5 pr-3">Bid</TableHeaderCell>
                        <TableHeaderCell numeric scope="col" className="py-1.5">Ask</TableHeaderCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {candidates.map((candidate) => (
                        <TableRow key={candidate.instrument_id} className={cn(candidate.chosen && 'font-semibold', !candidate.in_range && 'text-muted-foreground')}>
                          <TableCell className="py-1.5 pr-3">
                            {candidate.symbol ?? candidate.instrument_id} {candidate.issuer}
                            {candidate.chosen && <Badge tone="success" className="ml-2">bought</Badge>}
                          </TableCell>
                          <TableCell numeric className="py-1.5 pr-3">{formatNumber(candidate.barrier)}</TableCell>
                          <TableCell numeric className="py-1.5 pr-3">{candidate.bid ?? '-'}</TableCell>
                          <TableCell numeric className="py-1.5">{candidate.ask ?? '-'}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                )}
                <p className="text-xs text-muted-foreground">
                  The twenty closest to their knock-out level that were recorded and alive then; the lowest bid in the price range was bought.
                </p>
                </div>
            </Section>
          </div>
          <div className="min-w-0">
            <Section title="The signals">
              <dl className="flex flex-col gap-1.5">
                <Measure label="Bought on">
                  {opener ? (
                    <>
                      #{opener.id} <ActionBadge action={opener.action} /> {formatTime(opener.bar_closed_at ?? opener.arrived_at, timezone)}
                      {opener.alert?.title ? ` (${opener.alert.title})` : ''}
                    </>
                  ) : (
                    '-'
                  )}
                </Measure>
                <Measure label="Decided, filled">
                  {formatTime(trade.entry.decided_at, timezone)}, {formatTime(trade.entry.filled_at, timezone)}
                </Measure>
                <Measure label="Sold by">{soldBy(trade, closer)}</Measure>
              </dl>
            </Section>
          </div>
        </Columns>
      </div>
    </Panel>
  )
}

export function DayPage() {
  const { runId = '', day = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const { timezone, backtests_enabled: enabled } = useSession()
  const tradeId = Number(params.get('trade')) || null

  const runQuery = useQuery({ queryKey: ['backtest', runId], queryFn: () => api.backtest(runId), enabled })
  const run = runQuery.data
  const done = run?.status.state === 'done'
  const daysQuery = useQuery({ queryKey: ['backtest-days', runId], queryFn: () => api.backtestDays(runId), enabled: done, staleTime: Infinity })
  const tradesQuery = useQuery({
    queryKey: ['backtest-trades', runId, day],
    queryFn: () => api.backtestTrades(runId, { day }),
    enabled: done,
    staleTime: Infinity,
  })
  const signalsQuery = useQuery({
    queryKey: ['backtest-signals', runId, day],
    queryFn: () => api.backtestSignals(runId, { day }),
    enabled: done,
    staleTime: Infinity,
  })
  // The day drawn on Vela with the script that made its signals, as it ran.
  const scripted = run ? SCRIPTED.includes(run.request.source.kind) : false
  const indicatorQuery = useQuery({
    queryKey: ['backtest-day-indicator', runId, day],
    queryFn: () => api.backtestDayIndicator(runId, day),
    enabled: done && scripted,
    staleTime: Infinity,
    retry: false,
  })
  // Today's chart for TradingView's signals, and for a script that cannot be drawn.
  const plain = Boolean(run) && (!scripted || indicatorQuery.isError)
  const chartQuery = useDayChart(plain ? run?.request.chart : undefined, day)
  const trades = useMemo(() => tradesQuery.data?.items ?? [], [tradesQuery.data])
  const signals = useMemo(() => signalsQuery.data?.items ?? [], [signalsQuery.data])
  const selected = trades.find((trade) => trade.id === tradeId) ?? null
  const markers = useMemo(() => [...signalMarkers(signals), ...tradeMarkers(trades)], [signals, trades])
  const played = useMemo(() => dayPlayed(chartQuery.data?.candles ?? [], selected), [chartQuery.data, selected])

  const days = daysQuery.data?.items ?? []
  const record = days.find((entry) => entry.day === day)
  const traded = days.filter((entry) => entry.status === 'tested').map((entry) => entry.day)
  const place = traded.indexOf(day)
  const previous = place > 0 ? traded[place - 1] : traded.filter((entry) => entry < day).pop()
  const next = place >= 0 ? traded[place + 1] : traded.find((entry) => entry > day)
  // A trade clicked in a table below is opened above them: brought into view.
  const detail = useRef<HTMLDivElement>(null)
  const bringIntoView = useRef(false)
  const show = useCallback(
    (trade: BacktestTrade | number | null) => {
      const id = typeof trade === 'number' ? trade : trade?.id
      bringIntoView.current = Boolean(id)
      setParams((current) => {
        const changed = new URLSearchParams(current)
        if (id) changed.set('trade', String(id))
        else changed.delete('trade')
        return changed
      })
    },
    [setParams],
  )
  useEffect(() => {
    if (selected && bringIntoView.current) {
      bringIntoView.current = false
      landOn(detail.current, { block: 'start' })
    }
  }, [selected])

  // Asked about from here, the agent is given the chart as it is on screen, the script's drawings included: taken at
  // the click, before its sheet narrows the page, and attached to the new conversation as a file of the operator's.
  const snapshot = useRef<ChartSnapshot | null>(null)
  const [shot, setShot] = useState<File[] | null>(null)
  const askAgent = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!isPlainClick(event)) return
    const canvas = snapshot.current?.()
    if (canvas) void canvasFile(canvas, `chart-${day}.png`).then((file) => file && setShot([file]))
  }

  if (isNotFound(runQuery.error)) return <NotFoundState {...RUN_NOT_FOUND} />
  // A day the run's days do not list: outside its period, or no day at all.
  if (run && daysQuery.data && !record) {
    return (
      <NotFoundState
        title="No such day"
        description={`${run.name} covers ${formatDay(run.from)} to ${formatDay(run.to)}: the address names another day.`}
        parents={[...runParents(run), { label: run.name, href: `/backtests/${runId}` }]}
        suggestions={[
          { label: run.name, href: `/backtests/${runId}`, description: 'The run and its days' },
          { label: 'Backtests', href: '/backtests', description: 'Every run kept' },
        ]}
      />
    )
  }

  return (
    <>
      <PageHeader
        title={formatDay(day)}
        description={run ? `${run.name}: every signal of the day and what became of it, every trade and its turbo.` : undefined}
        parents={run ? [...runParents(run), { label: run.name, href: `/backtests/${runId}` }] : []}
        actions={
          <>
            <ButtonLink
              href={previous && `/backtests/${runId}/days/${previous}`}
              rel="prev"
              shortcut="p"
              variant="outline"
              size="sm"
              leftIcon={<ChevronLeft className="size-3.5" />}
            >
              Day before
            </ButtonLink>
            <ButtonLink
              href={next && `/backtests/${runId}/days/${next}`}
              rel="next"
              shortcut="n"
              variant="outline"
              size="sm"
              leftIcon={<ChevronRight className="size-3.5" />}
            >
              Day after
            </ButtonLink>
            {done && record && (
              <ButtonLink href={withAgent(params, NEW)} size="sm" variant="outline" leftIcon={<Sparkles className="size-3.5" />}
                onClick={askAgent}>
                Ask the AI agent about this day
              </ButtonLink>
            )}
          </>
        }
      />
      {!enabled ? (
        <BacktestsDisabled />
      ) : (
        <QueryState query={runQuery}>
          {(run) => (
            // The day's chart, the turbo's of the trade opened and the tables' rows are read and played together.
            <ChartGroup className="flex flex-col gap-6">
              {record && (
                <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
                  <Badge tone={record.status === 'tested' ? 'success' : 'neutral'}>{dayStatusLabel(record.status, run.turbos)}</Badge>
                  <span>
                    Day <SignedValue value={record.day_percent} kind="percent" />, <SignedValue value={record.profit_loss} kind="money" />
                  </span>
                  <span className="text-muted-foreground">
                    {record.trades} trade{record.trades === 1 ? '' : 's'},{' '}
                    {Object.values(record.signals).reduce((sum: number, count) => sum + (count ?? 0), 0)} signals
                    {record.recorded ? `, ${record.recorded.long} long and ${record.recorded.short} short turbos recorded` : ''}
                  </span>
                </div>
              )}

              <Panel
                bar
                // Vela's chart keeps the height it is given, and has tools of its own.
                expandable={plain}
                title={`${assetLabel(run.request.chart.asset)} · ${barsLabel(run.request.chart.bars)}`}
                description={
                  plain
                    ? 'The asset the strategy read, as it read it. Arrows: the signals of entry (✕ when nothing was bought) and the purchases (#); dots: the sales, with what each made.'
                    : 'The asset as the script read it, with the script drawn as it ran. Arrows: the signals (✕ when nothing was bought); the trades, bought (#) and sold with what each made, at the asset’s price then. The chart’s legend hides either.'
                }
              >
                {!plain ? (
                  <QueryState queries={[indicatorQuery, signalsQuery, tradesQuery]}>
                    {([indicator]) =>
                      (indicator.bars.length > 0 ? (
                        <Suspense fallback={<p className="py-6 text-center text-sm text-muted-foreground">Loading the chart…</p>}>
                          <RunDayChart
                            answer={indicator}
                            day={day}
                            signals={signals}
                            trades={trades}
                            selected={selected}
                            timeZone={timezone}
                            label={`${assetLabel(run.request.chart.asset)} on ${formatDay(day)}, with the script and the run's signals and trades`}
                            snapshotRef={snapshot}
                          />
                        </Suspense>
                      ) : (
                        <p className="py-6 text-center text-sm text-muted-foreground">No bar of the asset that day.</p>
                      ))}
                  </QueryState>
                ) : (
                  <QueryState query={chartQuery}>
                    {(chart) => (
                      <div className="flex flex-col gap-2">
                        {played && <Playback from={played.from} to={played.to} timeZone={chart.timeZone} />}
                        {chart.hasCandles ? (
                          <CandlestickChart
                            data={chart.candles}
                            timeZone={chart.timeZone}
                            decimals={chart.decimals}
                            showVolume={false}
                            markers={markers}
                            view={`${chart.key}|${selected?.id ?? 'day'}`}
                            focus={selected && tradeFocus(selected)}
                            pictureRef={snapshot}
                            height={448}
                            aria-label={`${assetLabel(run.request.chart.asset)} on ${formatDay(day)}`}
                          />
                        ) : (
                          <p className="py-6 text-center text-sm text-muted-foreground">No bar of the asset that day.</p>
                        )}
                        {scripted && indicatorQuery.error && (
                          <p className="text-xs text-muted-foreground">The script is not drawn: {indicatorQuery.error.message}</p>
                        )}
                      </div>
                    )}
                  </QueryState>
                )}
              </Panel>

              {selected && (
                <div ref={detail} className="scroll-mt-14">
                  <TradeDetail run={run} trade={selected} day={day} signals={signals} />
                </div>
              )}

              <Panel title="Trades of the day" description="A click on a trade shows it on the chart and opens it on its turbo's.">
                <QueryState query={tradesQuery}>
                  <TradesTable runId={runId} trades={trades} timezone={timezone} onShow={(trade) => show(trade.id === selected?.id ? null : trade)} withDay={false} />
                </QueryState>
              </Panel>

              <Panel title="Signals of the day">
                <QueryState query={signalsQuery}>
                  <SignalsTable runId={runId} signals={signals} timezone={timezone} withDay={false} onTrade={(id) => show(id)} />
                </QueryState>
              </Panel>
            </ChartGroup>
          )}
        </QueryState>
      )}
      {run && done && record && (
        <AgentSheet subject={{ kind: 'run', id: run.id, day, label: `${run.name}, ${formatDay(day)}` }} initialFiles={shot} />
      )}
    </>
  )
}
