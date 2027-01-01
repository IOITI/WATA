import { formatPercent, LiveLineChart } from 'ioiti-ui'
import { useCallback, useMemo } from 'react'

import type { Position } from '@/lib/types'

import { liveSamples, onLiveSample } from './liveSamples'

const WINDOW_SECONDS = 15 * 60

const formatValue = (value: number) => formatPercent(value, true)
const formatTick = (value: number) => `${value.toFixed(1)}%`

/**
 * An open position's performance as the position monitor publishes it, scrolling over the last fifteen minutes.
 * Hovering or touching it stops it, to read a moment. What it is now is said beside it (PositionLiveValue), with its age.
 */
export function LivePositionChart({ position }: { position: Position }) {
  const id = position.position_id
  const initialPoints = useMemo(() => liveSamples(id), [id])
  const source = useCallback(
    (push: (value: number, time?: number) => void) =>
      onLiveSample((positionId, sample) => {
        if (positionId === id) push(sample.v, sample.t)
      }),
    [id],
  )
  const name = position.instrument_name ?? `Position ${id}`

  return (
    <figure className="min-w-0">
      <LiveLineChart
        key={id}
        initialPoints={initialPoints}
        source={source}
        intervalMs={5_000}
        windowSeconds={WINDOW_SECONDS}
        height={160}
        color="var(--chart-series)"
        formatValue={formatValue}
        formatTick={formatTick}
        showReadout={false}
        aria-label={`Performance of ${name} over the last 15 minutes`}
      />
      <figcaption className="mt-2 text-xs text-muted-foreground">
        No recorded price of its turbo to draw: its performance as the position monitor says it, from when this tab first
        read it.
      </figcaption>
    </figure>
  )
}
