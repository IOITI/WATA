import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChartGroup, Playback, QueryState } from 'ioiti-ui'
import { CandlestickChart } from 'ioiti-ui/candles'
import { useMemo } from 'react'

import { momentOf } from '@/features/prices/chartData'
import { timeChart } from '@/features/prices/chartModel'
import { api } from '@/lib/api'
import type { Position } from '@/lib/types'

import { LivePositionChart } from './LivePositionChart'
import { exitLabel, exitsOnChart, positionFocus, positionLines, positionMarkers, reasonLevel } from './positionMarks'

/** How often the bars of a position still open are read again: the recorder keeps one every ten seconds. */
const EVERY_MS = 10_000
/** What is read before the purchase of one still open: enough to see what led to it, and not its whole day at each look. */
const BEFORE_S = 30 * 60

/**
 * A position on the chart of its turbo, as the price recorder kept it, with the index below: the signal that opened it,
 * where it was bought and sold, and its levels while it was held. As a backtest's trade is drawn. The trade can be played
 * again, from a little before its signal to a little after its sale. One still open goes on to `today`, its bars as they
 * are kept, with the levels WATA sells it at; where its turbo is not recorded, the values of the position monitor.
 */
export function PositionChart({ position, today }: { position: Position; today?: string }) {
  const held = position.position_status === 'Open'
  const refsQuery = useQuery({
    queryKey: ['position-chart', position.position_id],
    queryFn: () => api.positionChart(position.position_id),
    staleTime: Infinity,
  })
  const refs = refsQuery.data
  const chartQuery = useQuery({
    queryKey: ['position-chart-bars', refs?.turbo, refs?.index, refs?.day, held && today],
    enabled: !!refs?.turbo && !!refs?.day,
    staleTime: held ? 0 : 10 * 60_000,
    refetchInterval: held && EVERY_MS,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const period = { from: refs!.day!, to: (held && today) || refs!.day! }
      const opened = held ? momentOf(position.execution_time_open) : null
      const after = opened === null ? undefined : Math.floor(opened / 1000) - BEFORE_S
      const [prices, index] = await Promise.all([
        api.assetBars(refs!.turbo!, period, 10, after),
        refs!.index ? api.assetBars(refs!.index, period, 10, after).catch(() => null) : Promise.resolve(null),
      ])
      return timeChart({ prices, index }, 'bid')
    },
  })
  const chart = chartQuery.data
  const signal = refs?.signal ?? null
  const markers = useMemo(() => positionMarkers(position, signal), [position, signal])
  const lines = useMemo(() => (chart ? positionLines(position, chart.bars) : []), [chart, position])
  const level = reasonLevel(position.position_close_reason, position.position_open_price)
  const newest = chart?.bars.at(-1)
  const focus = positionFocus(position, signal, undefined, newest ? newest[0] * 1000 : null)

  // Nothing recorded of it, or nothing since the purchase: what the position monitor publishes, from now on.
  if (held && ((refsQuery.isError && !refs) || (chartQuery.isError && !chart) || (refs && !refs.turbo) || (chart && lines.length === 0))) {
    return <LivePositionChart position={position} />
  }
  if (refsQuery.isError && !refs) return null
  if (refs && !refs.turbo) {
    return <p className="text-xs text-muted-foreground">Its turbo was not recorded by the price recorder: no chart of it.</p>
  }
  return (
    <QueryState isPending={refsQuery.isPending || chartQuery.isPending} error={chartQuery.error} hasData={!!chart}>
      {chart && (
        <ChartGroup className="flex flex-col gap-2">
          {focus && !held && <Playback aria-label="The trade, played again" from={focus.from} to={focus.to} timeZone={chart.timeZone} />}
          <CandlestickChart
            data={chart.candles}
            timeZone={chart.timeZone}
            decimals={chart.decimals}
            showVolume={false}
            markers={markers}
            lines={lines}
            pane={chart.index}
            view={`${chart.key}|${position.position_id}`}
            focus={focus}
            height={held ? 280 : 352}
            aria-label={`The bid of ${position.instrument_symbol ?? position.instrument_name ?? 'the turbo'}, with the index below`}
          />
          <p className="text-xs text-muted-foreground">
            {held
              ? [
                  'Its bid every ten seconds and the index below, with the price paid and where WATA sells it.',
                  ...exitsOnChart(position).tooFar.map((level) => `${exitLabel(level)} is too far away to be drawn.`),
                ].join(' ')
              : `Its bid every ten seconds as the price recorder kept it, and the index below, with the price paid${level ? `, the level of its close (${level.label.toLowerCase()})` : ''} and its best and worst while held, dashed.`}
          </p>
        </ChartGroup>
      )}
    </QueryState>
  )
}
