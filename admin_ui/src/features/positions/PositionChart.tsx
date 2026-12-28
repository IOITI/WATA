import { useQuery } from '@tanstack/react-query'
import { ChartGroup, Playback, QueryState } from 'ioiti-ui'
import { CandlestickChart } from 'ioiti-ui/candles'
import { useMemo } from 'react'

import { timeChart } from '@/features/prices/chartModel'
import { api } from '@/lib/api'
import type { Position } from '@/lib/types'

import { positionFocus, positionLines, positionMarkers, reasonLevel } from './positionMarks'

/**
 * A closed position on the chart of its turbo, as the price recorder kept it, with the index below: the signal
 * that opened it, where it was bought and sold, and its levels while it was held. As a backtest's trade is drawn. The
 * trade can be played again, from a little before its signal to a little after its sale.
 */
export function PositionChart({ position }: { position: Position }) {
  const refsQuery = useQuery({
    queryKey: ['position-chart', position.position_id],
    queryFn: () => api.positionChart(position.position_id),
    staleTime: Infinity,
  })
  const refs = refsQuery.data
  const chartQuery = useQuery({
    queryKey: ['position-chart-bars', refs?.turbo, refs?.index, refs?.day],
    enabled: !!refs?.turbo && !!refs?.day,
    staleTime: 10 * 60_000,
    queryFn: async () => {
      const period = { from: refs!.day!, to: refs!.day! }
      const [prices, index] = await Promise.all([
        api.assetBars(refs!.turbo!, period, 10),
        refs!.index ? api.assetBars(refs!.index, period, 10).catch(() => null) : Promise.resolve(null),
      ])
      return timeChart({ prices, index }, 'bid')
    },
  })
  const chart = chartQuery.data
  const signal = refs?.signal ?? null
  const markers = useMemo(() => positionMarkers(position, signal), [position, signal])
  const lines = useMemo(() => (chart ? positionLines(position, chart.bars) : []), [chart, position])
  const level = reasonLevel(position.position_close_reason, position.position_open_price)
  const focus = positionFocus(position, signal)

  if (refsQuery.isError) return null
  if (refs && !refs.turbo) {
    return <p className="text-xs text-muted-foreground">Its turbo was not recorded by the price recorder: no chart of it.</p>
  }
  return (
    <QueryState isPending={refsQuery.isPending || chartQuery.isPending} error={chartQuery.error} hasData={!!chart}>
      {chart && (
        <ChartGroup className="flex flex-col gap-2">
          {focus && <Playback aria-label="The trade, played again" from={focus.from} to={focus.to} timeZone={chart.timeZone} />}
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
            height={352}
            aria-label={`The bid of ${position.instrument_symbol ?? position.instrument_name ?? 'the turbo'}, with the index below`}
          />
          <p className="text-xs text-muted-foreground">
            Its bid every ten seconds as the price recorder kept it, the index below. The solid line is the price paid; the
            dashed ones its best and worst while held{level ? `, and the line of its close: ${level.label.toLowerCase()}` : ''}.
            {signal ? ' The first arrow is the signal that opened it.' : ''}
          </p>
        </ChartGroup>
      )}
    </QueryState>
  )
}
