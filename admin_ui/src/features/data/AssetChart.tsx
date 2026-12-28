import { Button, cn, Disclosure, ExportButton, Fold, Freshness, Hint, Panel, QueryState, Skeleton, Switch, Views } from 'ioiti-ui'
import type { QueryLike } from 'ioiti-ui'
import { CandlestickChart } from 'ioiti-ui/candles'
import { MoveHorizontal } from 'lucide-react'
import { useCallback, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { RangeBarsTable, TimeBarsTable } from '@/features/prices/BarsTable'
import {
  allowedIntervals,
  daysBetween,
  instrumentLabel,
  intervalLabel,
  INTERVALS,
  signalMarkers,
  tradeMarkers,
} from '@/features/prices/chartData'
import type { ChartMark, QuotedCandle, RangeCandle, Side } from '@/features/prices/chartData'
import { quoteDetails, rangeBarsCsv, rangeDetails, timeBarsCsv } from '@/features/prices/chartModel'
import type { ChartModel } from '@/features/prices/chartModel'
import { GapsPanel } from '@/features/prices/GapsPanel'
import { RangeControl } from '@/features/prices/RangeControl'
import { rememberedRange, rememberRange } from '@/features/prices/rangeMemory'
import { rememberedSignals, rememberSignals } from '@/features/prices/signalMemory'
import type { ChartView } from '@/features/prices/view'
import type { InstrumentAvailability, PriceInstrument } from '@/lib/types'

import { useAssetChart } from './useAssetChart'
import { useLiveTail } from './useLiveTail'
import type { LiveStatus } from './useLiveTail'

/** Range bars are made of closed ten seconds: asked for again at most this often while the stream closes them. */
const RANGE_RELOAD_MS = 10_000

const NO_MARKS: ChartMark[] = []
const SIDES: { id: Side; label: string }[] = [
  { id: 'bid', label: 'Bid' },
  { id: 'ask', label: 'Ask' },
]

/** Beside the dot, what it cannot tell: why the feed is cut, that no quote is due, how late the last one was. */
function streamSaid({ live, detail, market, delayMs }: LiveStatus): string | null {
  if (!live) return detail
  if (market === 'closed') return 'market closed'
  return delayMs === null ? null : `${Math.round(delayMs)} ms`
}

/**
 * Whether the chart follows the stream, and how late it is: Capital.com's
 * time of the last quote to now. Its dot beats as quotes come (Freshness),
 * and says since when they are cut off: the stream to this page closed, or
 * the server without the feed's prices, which it says itself.
 */
export function LiveBadge({ status }: { status: LiveStatus }) {
  const said = status.connected ? streamSaid(status) : null
  return (
    <Hint content="Capital.com's time of the last quote to now, as the server's clock counts" wrap>
      <span className="inline-flex items-center gap-1.5 rounded-full border border-border px-2.5 py-0.5 text-xs tabular-nums">
        <Freshness
          label="Live prices"
          connected={status.connected}
          at={status.at}
          state={status.connected && !status.live ? 'cut' : undefined}
        />
        {said && <span>· {said}</span>}
      </span>
    </Hint>
  )
}

function Legend({
  indexName,
  hasTrades,
  hasSignals,
  hasVolume,
}: {
  indexName?: string
  hasTrades: boolean
  hasSignals: boolean
  hasVolume: boolean
}) {
  return (
    <ul aria-label="Legend" className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      <li className="flex items-center gap-1.5">
        <span aria-hidden className="h-3 w-1.5 rounded-[1px] border" style={{ borderColor: 'var(--chart-positive)' }} />
        Rose
      </li>
      <li className="flex items-center gap-1.5">
        <span aria-hidden className="h-3 w-1.5 rounded-[1px]" style={{ backgroundColor: 'var(--chart-negative)' }} />
        Fell
      </li>
      {indexName && (
        <li className="flex items-center gap-1.5">
          <span aria-hidden className="h-0.5 w-3 rounded-full" style={{ backgroundColor: 'var(--chart-series)' }} />
          {indexName}, lower panel
        </li>
      )}
      {hasTrades && (
        <>
          <li>
            <span aria-hidden>▲</span> Bought
          </li>
          <li>
            <span aria-hidden>▼</span> Sold
          </li>
        </>
      )}
      {hasSignals && (
        <li>
          <span aria-hidden>●</span> Signal
        </li>
      )}
      {hasVolume && (
        <li className="flex items-center gap-1.5">
          <span aria-hidden className="h-3 w-1.5 rounded-[1px] opacity-40" style={{ backgroundColor: 'var(--chart-series)' }} />
          Quote changes, bottom
        </li>
      )}
    </ul>
  )
}

/**
 * What a range bar is and how these are made: read once, so closed until asked
 * for. A disclosure, not a tooltip: a finger and a keyboard open it too.
 */
function AboutRangeBars({ tick, side, unit }: { tick: string; side: Side; unit: string }) {
  return (
    <Disclosure summary={<span className="font-normal">About range bars</span>} className="text-xs">
      <div className="max-w-3xl space-y-1.5 text-muted-foreground">
        <p>
          A range bar ends when the price has left a range of the size set, however long that took. It closes at its
          high or at its low, and the next bar opens there.
        </p>
        <p>
          R counts ticks, as in TradingView: 1R is one tick, the smallest step of these prices ({tick} {unit}).
          TradingView counts in the ticks of its own symbol, which may be another size (0.25 on NQ futures, where
          60R is 15 points): compare the price move, not the number of ticks.
        </p>
        <p>
          Built from the ten-second bars of the {side}. Inside ten seconds the low is taken to come before the high
          when the price rose, after it when it fell.
        </p>
        <p>
          Nothing is made up for a time that was not recorded: after more than a minute without a bar, the bar in
          progress ends as it is and the chart leaves one empty slot.
        </p>
      </div>
    </Disclosure>
  )
}

function Export({ chart, asset }: { chart: ChartModel | undefined; asset: PriceInstrument }) {
  const name = asset.symbol ?? (asset.uic === null ? asset.key : String(asset.uic))
  const timeCsv = useMemo(() => timeBarsCsv(chart?.timeZone ?? 'UTC'), [chart?.timeZone])
  const rangeCsv = useMemo(() => rangeBarsCsv(chart?.timeZone ?? 'UTC'), [chart?.timeZone])
  if (chart?.kind === 'range') {
    return <ExportButton name={`wata-prices-${name}-range-${chart.size}`} rows={chart.rows} columns={rangeCsv} />
  }
  return <ExportButton name={`wata-prices-${name}-${chart?.interval ?? 0}s`} rows={chart?.bars ?? []} columns={timeCsv} />
}

interface AssetChartProps {
  asset: PriceInstrument
  /** Under a turbo, its index, drawn in a panel below the prices. */
  index: PriceInstrument | null
  view: ChartView
  onViewChange: (view: ChartView) => void
  /** The period includes today and the asset is still recorded: read again every half minute. */
  live: boolean
  /** full: the chart of the asset's page; compact: that of an opened row of the Assets View. */
  variant?: 'full' | 'compact'
  /** What is missing of the asset in the period (recorded by Saxo), beside the recorder's own gaps. */
  availability?: InstrumentAvailability
  /** In place of the recorder's gaps, for a history with no recorder behind it: what was fetched of each day. */
  coverage?: ReactNode
}

/**
 * The chart of one asset, with what is needed to read it: the bars and their
 * length (or range bars), the side of the quote, the figures of the bar
 * pointed at (the chart's own), the trades and signals placed on it, and, in
 * full, what was not recorded and the bars as a table.
 */
export function AssetChart({
  asset,
  index,
  view,
  onViewChange,
  live,
  variant = 'full',
  availability,
  coverage,
}: AssetChartProps) {
  const { timezone } = useSession()
  const full = variant === 'full'
  // Capital.com's prices come as a stream: the chart moves with each quote.
  const streaming = live && asset.provider === 'capital'
  const { chart, stale, ranged, chartQuery, contextQuery, context, refusal, built, chooseAutoAgain, prices, reload } = useAssetChart({
    asset,
    index,
    view,
    live,
    streaming,
  })
  const rangeReloadedAt = useRef(0)
  const { chart: liveChart, status: liveStatus } = useLiveTail({
    assetRef: streaming ? asset.ref : null,
    prices,
    side: view.side,
    onBar: () => {
      // Range bars are built from closed ten seconds, on the server.
      if (!ranged || Date.now() - rangeReloadedAt.current < RANGE_RELOAD_MS) return
      rangeReloadedAt.current = Date.now()
      void chartQuery.refetch()
    },
    onResync: () => void reload(),
  })
  // The quote changes of each bar, along the bottom: shown by default where they are the stream's own volume.
  const [volumeShown, setVolumeShown] = useState(asset.provider === 'capital')
  const possibleIntervals = allowedIntervals(daysBetween(view.from, view.to))

  // The signals can be left out of the chart: on a busy day they hide the prices they are about.
  const [signalsShown, setSignalsShown] = useState(rememberedSignals)
  const { markers, pane, hasTrades, hasSignals } = useMemo(() => {
    // On the turbo's own chart a trade sits at the price paid or received.
    const trades = chart && context ? tradeMarkers(context.trades, chart.instrument.role === 'turbo') : NO_MARKS
    const signals = context && signalsShown ? signalMarkers(context.signals) : NO_MARKS
    const drawn = { hasTrades: trades.length > 0, hasSignals: signals.length > 0 }
    // Signals are about the index: on its line when it is there.
    if (chart?.index) return { markers: trades, pane: { ...chart.index, markers: signals }, ...drawn }
    return { markers: [...trades, ...signals], pane: undefined, ...drawn }
  }, [chart, context, signalsShown])

  // What is said of a bar besides its prices. The quote changes among them, where they are not drawn as its volume.
  const ofQuote = useCallback((bar: QuotedCandle) => (chart?.kind === 'time' ? quoteDetails(chart, bar, !volumeShown) : []), [chart, volumeShown])
  const ofRange = useCallback((bar: RangeCandle) => (chart?.kind === 'range' ? rangeDetails(chart, bar) : []), [chart])

  const [refits, setRefits] = useState(0)
  const shownLabel = chart ? instrumentLabel(chart.instrument) : instrumentLabel(asset)
  const sideLabel = chart?.side === 'ask' ? 'Ask' : 'Bid'
  // A price move is counted in the asset's currency; an index moves in points.
  const unit = asset.role === 'underlying' ? 'pts' : (asset.currency ?? '')
  // The same for bars of a fixed length and range bars: one chart, which goes from one to the other where it stands.
  const shared = chart && {
    timeZone: chart.timeZone,
    decimals: chart.decimals,
    markers,
    pane,
    view: `${chart.key}|${refits}`,
    height: full ? (chart.index ? 480 : 368) : chart.index ? 352 : 272,
    'aria-label': `${sideLabel} of ${shownLabel} in ${chart.barsLabel}`,
  }

  const chooseRange = (range: number | 'auto') => {
    rememberRange(asset.role, range)
    if (range === 'auto') chooseAutoAgain()
    onViewChange({ ...view, range })
  }

  const controls = (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
      {/* Tighter on a phone, so that all seven fit one row with none of them out of sight:
          a second row costs the chart forty pixels, and a row that scrolls hides "Range". */}
      <div role="group" aria-label="Bars" className="flex flex-wrap gap-1 sm:gap-1.5">
        {INTERVALS.map((seconds) => {
          const possible = possibleIntervals.includes(seconds)
          const active = !ranged && seconds === view.interval
          const button = (
            <Button
              key={seconds}
              variant={active ? 'primary' : 'outline'}
              size="sm"
              className="max-sm:px-1.5"
              aria-pressed={active}
              disabled={!possible}
              onClick={() => onViewChange({ ...view, interval: seconds, range: null })}
            >
              {intervalLabel(seconds)}
            </Button>
          )
          // Disabled: its hint says why.
          return possible ? button : (
            <Hint key={seconds} content="Too many bars for this period: choose a shorter one" wrap>
              {button}
            </Hint>
          )
        })}
        {full && (
          <Button
            variant={ranged ? 'primary' : 'outline'}
            size="sm"
            className="max-sm:px-1.5"
            aria-pressed={ranged}
            onClick={() => {
              if (!ranged) onViewChange({ ...view, range: rememberedRange(asset.role) })
            }}
          >
            Range
          </Button>
        )}
      </div>
      <div role="group" aria-label="Side of the quote" className="flex gap-1.5">
        {SIDES.map((side) => (
          <Button
            key={side.id}
            variant={side.id === view.side ? 'primary' : 'outline'}
            size="sm"
            aria-pressed={side.id === view.side}
            onClick={() => onViewChange({ ...view, side: side.id })}
          >
            {side.label}
          </Button>
        ))}
      </div>
      {/* Another icon than the button of its panel, which makes it all large. */}
      <Button variant="ghost" size="sm" leftIcon={<MoveHorizontal className="size-3.5" />} onClick={() => setRefits((count) => count + 1)}>
        Whole period
      </Button>
      {streaming && <LiveBadge status={liveStatus} />}
      {full && (
        <div className="sm:ml-auto">
          <Export chart={chart} asset={asset} />
        </div>
      )}
    </div>
  )

  // What is drawn, as a query is read: an earlier chart while another view's bars come, or where its range is refused.
  const drawn: QueryLike<ChartModel> = {
    isPending: chartQuery.isPending,
    error: refusal ? null : chartQuery.error,
    data: chart,
    isPlaceholderData: chartQuery.isPlaceholderData || stale,
    refetch: chartQuery.refetch,
  }
  const drawing = (
    <QueryState query={drawn} skeleton={<Skeleton className={cn('w-full rounded-xl', full ? 'h-[26rem]' : 'h-[18rem]')} />}>
      {/* A side or a period without a bar says so in the chart's place. */}
      <Views value={chart?.hasCandles ? 'chart' : 'none'}>
        {chart?.hasCandles ? (
          <div className="flex flex-col gap-3 transition-opacity">
            {/* Under the chart on a phone: the chart is what was come for. */}
            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 max-sm:order-last">
              <Legend
                indexName={chart.index?.label}
                hasTrades={hasTrades}
                hasSignals={hasSignals}
                hasVolume={volumeShown && chart.kind === 'time'}
              />
              {/* With the legend, which says what is drawn, and not in the row of buttons above: one more
                  there wraps it. Not "Signals" alone: that is the name of a page in the menu. */}
              {full && (
                <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
                  {chart.kind === 'time' && (
                    <Switch label="Volume" checked={volumeShown} onChange={setVolumeShown} className="gap-2" />
                  )}
                  <Switch
                    label="Signal marks"
                    checked={signalsShown}
                    onChange={(shown) => {
                      rememberSignals(shown)
                      setSignalsShown(shown)
                    }}
                    className="gap-2"
                  />
                </div>
              )}
            </div>
            {chart.kind === 'time' ? (
              <CandlestickChart
                {...shared}
                data={chart.candles}
                live={streaming ? liveChart : null}
                showVolume={volumeShown}
                volumeLabel="Quote changes"
                details={ofQuote}
              />
            ) : (
              <CandlestickChart {...shared} data={chart.candles} details={ofRange} />
            )}
          </div>
        ) : (
          <p className="py-10 text-center text-sm text-muted-foreground">
            {/* An asset is listed because it has bars: with none on the ask, it is the ask that is missing. */}
            {chart?.side === 'ask' && (chart.hasBars || chart.kind === 'range')
              ? `No ask was recorded for ${shownLabel} in this period: the bid is what there is.`
              : `No bar of ${shownLabel} in this period.`}
          </p>
        )}
      </Views>
    </QueryState>
  )

  const footer = (
    <p className="text-xs text-muted-foreground">
      Pinch, or scroll with ⌘ or Ctrl held, to zoom; drag to move.
      {streaming
        ? ranged
          ? ' Range bars are built again as the stream closes each ten seconds.'
          : ' Follows Capital.com’s stream: each quote moves the last bar.'
        : live
          ? ' Read again every 30 seconds.'
          : ''}
    </p>
  )

  if (!full) {
    return (
      <div className="flex min-w-0 flex-col gap-3">
        {controls}
        {drawing}
        {footer}
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <Panel
        bar
        expandable
        title={instrumentLabel(asset)}
        description={[asset.description, asset.symbol, asset.currency].filter(Boolean).join(' · ')}
      >
        <div className="flex flex-col gap-4">
          {controls}
          <Fold open={ranged}>
            <RangeControl built={built} unit={unit} auto={view.range === 'auto'} refusal={refusal} onChange={chooseRange} />
          </Fold>
          {drawing}
          {footer}
          <Fold open={ranged}>
            <AboutRangeBars tick={built ? built.tick.toFixed(built.decimals) : '0.01'} side={view.side} unit={unit} />
          </Fold>
        </div>
      </Panel>

      {coverage ?? (
        <GapsPanel
          gaps={context?.gaps}
          own={availability}
          error={contextQuery.error}
          timeZone={chart?.timeZone ?? timezone}
          hours={asset.provider === 'capital' ? 'the market’s opening hours' : undefined}
        />
      )}

      {chart?.kind === 'time' && <TimeBarsTable chart={chart} />}
      {chart?.kind === 'range' && <RangeBarsTable chart={chart} />}
    </div>
  )
}
