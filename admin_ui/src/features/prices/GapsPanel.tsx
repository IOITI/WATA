import {
  ErrorText,
  formatDateTime,
  formatDuration,
  formatTime,
  Panel,
  Section,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  useDescribeError,
} from 'ioiti-ui'
import { CircleCheck } from 'lucide-react'
import { useMemo } from 'react'

import type { InstrumentAvailability, PriceGap, PriceStretch } from '@/lib/types'

const REASONS: Record<PriceGap['reason'] | PriceStretch['reason'], string> = {
  down: 'Recorder not running',
  silent: 'No quote arriving',
  unquoted: 'No quote for this instrument',
  stopped: 'No more quote for this instrument',
  frozen: 'Its quote frozen',
}

/** How many gaps its frame shows without scrolling. */
const ROWS_SHOWN = 6

interface GapsPanelProps {
  /** undefined while loading; null when the period is too long for the gaps to be worked out. */
  gaps: PriceGap[] | null | undefined
  /**
   * What is missing from the instrument shown alone: the times Saxo sent no
   * quote for it while the recorder was receiving others.
   */
  own?: InstrumentAvailability
  /** Why the gaps, the trades and the signals could not be read. */
  error?: Error | null
  timeZone: string
  /** When a missing bar counts: WATA's trading hours, or a market's own hours (Capital.com). */
  hours?: string
  /** The bar beside its title, where it is the panel its page is about (a provider's recording). */
  bar?: boolean
}

/**
 * What is missing from the recording, during trading hours: a backtest must
 * know where its data has holes. The recorder's own gaps, which every
 * instrument has, and those of the instrument shown.
 */
export function GapsPanel({ gaps: recorded, own, error, timeZone, hours = 'trading hours', bar = false }: GapsPanelProps) {
  const describe = useDescribeError()
  const gaps = useMemo<(PriceGap | PriceStretch)[] | null | undefined>(
    () => recorded && [...recorded, ...(own?.stretches ?? [])].sort((a, b) => a.start.localeCompare(b.start)),
    [recorded, own],
  )
  const total = (gaps ?? []).reduce((seconds, gap) => seconds + gap.seconds, 0)
  // Only the longest stretches of an instrument are given: say so when there are more.
  const left = own ? own.stretch_count - own.stretches.length : 0

  return (
    <Panel
      bar={bar}
      // More of them than its frame shows: large, it shows them all at once.
      expandable={(gaps?.length ?? 0) > ROWS_SHOWN}
      title="Recording gaps"
      description={
        gaps && gaps.length > 0
          ? `${gaps.length} in ${hours}, ${formatDuration(total * 1000)} in all. No bar exists for these times.${
              left > 0 ? ` ${left} shorter ones of this instrument are not listed.` : ''
            }`
          : `Times in ${hours} for which no bar exists.`
      }
      bodyClassName="pt-3"
    >
      {gaps === undefined && error ? (
        <ErrorText>The gaps, and the trades and signals on the chart, could not be loaded: {describe(error)}</ErrorText>
      ) : gaps === undefined ? (
        <Skeleton className="h-5 w-64" />
      ) : gaps === null ? (
        <p className="text-sm text-muted-foreground">Not worked out for a period longer than 31 days.</p>
      ) : gaps.length === 0 ? (
        <p className="flex items-center gap-2 text-sm">
          <CircleCheck aria-hidden className="size-4 text-positive" />
          Recorded without interruption during trading hours.
        </p>
      ) : (
        // No taller than sixteen rem: its rows scroll in its frame, under headings that stay in sight.
        <Table density="compact" maxHeight="16rem" aria-label="Recording gaps">
          <TableHead>
            <TableRow>
              <TableHeaderCell>From</TableHeaderCell>
              <TableHeaderCell>To</TableHeaderCell>
              <TableHeaderCell numeric>Lasted</TableHeaderCell>
              <TableHeaderCell>Why</TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {gaps.map((gap) => (
              <TableRow key={`${gap.start}|${gap.reason}`}>
                <TableCell className="tabular-nums">{formatDateTime(gap.start, timeZone)}</TableCell>
                <TableCell className="tabular-nums">{formatTime(gap.end, timeZone)}</TableCell>
                <TableCell numeric>{formatDuration(gap.seconds * 1000)}</TableCell>
                <TableCell>{REASONS[gap.reason] ?? gap.reason}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {own && own.frozen_stretches.length > 0 && (
        <Section
          title="Its quote frozen"
          description={`Bars written, nothing received from Saxo, its last quote again${
            own.frozen > own.frozen_stretches.length ? `: the ${own.frozen_stretches.length} longest of ${own.frozen}` : ''
          }.`}
          className="mt-5"
        >
          <ul className="flex flex-col gap-1 text-xs tabular-nums">
            {own.frozen_stretches.map((stretch) => (
              <li key={stretch.start}>
                {formatDateTime(stretch.start, timeZone)} to {formatTime(stretch.end, timeZone)}, {formatDuration(stretch.seconds * 1000)}
              </li>
            ))}
          </ul>
        </Section>
      )}
    </Panel>
  )
}
