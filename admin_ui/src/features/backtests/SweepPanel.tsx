import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, AlertDescription, Button, formatDay, formatNumber, formatPercent, Matrix, Panel, QueryState } from 'ioiti-ui'
import { useState } from 'react'
import { useNavigate } from 'react-router'

import { CompareCurvesChart, CurvesLegend } from '@/components/charts/PerformanceCharts'
import { api } from '@/lib/api'
import type { BacktestField, BacktestNoiseLevel, BacktestSummary, BacktestSweep } from '@/lib/types'

import { choiceTrust, daysRange, NOISE_AXES, noiseSentences, STRESS_AXES, stressVerdict, walkForwardCurves, walkForwardSentence } from './robustness'
import { axisName, METRICS, sweepGrid, sweepVerdict } from './sweep'
import type { Metric, Part } from './sweep'
import { plateauSentences } from './why'

const PARTS: { id: Part; label: string }[] = [
  { id: 'tuning', label: 'Days to choose on' },
  { id: 'held_out', label: 'Days held out' },
  { id: 'whole', label: 'All days' },
]

/**
 * A sweep's cells as the package's matrix: each its figure, tinted by it, a button when it can be picked. A sweep of
 * one setting has one column, named by the figure shown.
 */
export function SweepTable({
  sweep,
  metric,
  part,
  labels,
  marked,
  markedLabel = 'Best',
  onPick,
  disabled,
}: {
  sweep: BacktestSweep
  metric: Metric
  part: Part
  labels: Record<string, string>
  /** The cell outlined: the one chosen, or the run as it was. */
  marked?: number | null
  /** Why it is outlined, in a word a screen reader hears too. */
  markedLabel?: string
  onPick?: (cell: number) => void
  disabled?: boolean
}) {
  const grid = sweepGrid(sweep, metric, part)
  const [first, second] = sweep.axes
  const width = grid.columns.length
  // A row and a column are asked for by their place: a value may be there twice, and a cell is its place in the sweep.
  const rows = grid.rows.map((row, index) => ({ id: String(index), label: String(row) }))
  const columns = grid.columns.map((column, index) => ({ id: String(index), label: second ? String(column) : metric.label }))
  const rowsName = axisName(first, labels)
  return (
    <Matrix
      aria-label={`${metric.label} by ${(second ? `${rowsName} and ${axisName(second, labels)}` : rowsName).toLowerCase()}`}
      rows={rows}
      columns={columns}
      value={(row, column) => grid.cells[Number(row)]?.[Number(column)]?.value}
      format={(value) => (metric.percent ? formatPercent(value, metric.signed) : formatNumber(value))}
      scale={metric.signed ? 'signed' : 'unsigned'}
      corner={second ? `${rowsName} ↓ · ${axisName(second, labels)} →` : rowsName}
      marked={
        marked == null ? undefined : { row: String(Math.floor(marked / width)), column: String(marked % width), label: markedLabel }
      }
      onCellPress={onPick && ((row, column) => onPick(Number(row) * width + Number(column)))}
      pending={disabled}
    />
  )
}

/**
 * A sweep's combinations side by side, what it says about choosing a value, and a combination made a run of its own.
 * ``stress``: a stress sweep (later and dearer fills); ``noise``: a fill-noise stress, its levels as its summary says them.
 */
export function SweepPanel({
  runId,
  fields,
  stress = false,
  noise,
}: {
  runId: string
  fields: readonly BacktestField[]
  stress?: boolean
  noise?: readonly BacktestNoiseLevel[]
}) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [metricId, setMetricId] = useState(METRICS[0].id)
  const noisy = noise !== undefined
  // A stress chooses nothing: all its days are what it says.
  const choosing = !stress && !noisy
  const [part, setPart] = useState<Part>(choosing ? 'tuning' : 'whole')
  const sweepQuery = useQuery({ queryKey: ['backtest-sweep', runId], queryFn: () => api.backtestSweep(runId), staleTime: Infinity })
  const sweep = sweepQuery.data
  const labels = {
    ...Object.fromEntries(fields.map((field) => [field.name, field.label])),
    ...(stress ? STRESS_AXES : {}),
    ...(noisy ? NOISE_AXES : {}),
  }
  const cellRun = useMutation({
    mutationFn: (cell: number) => api.runSweepCell(runId, cell),
    onSuccess: async (run) => {
      await queryClient.invalidateQueries({ queryKey: ['backtests'] })
      navigate(`/backtests/${run.id}`)
    },
  })
  const metric = METRICS.find((entry) => entry.id === metricId) ?? METRICS[0]

  return (
    <Panel
      title={stress ? 'Later and dearer fills' : noisy ? 'Fills moved at random' : 'The combinations'}
      description={
        stress
          ? 'The same signals on the same days, each order filled later (rows) and at a worse price a turbo (columns) than the run was. Its own fills are the first cell.'
          : noisy
            ? 'The same signals on the same days, each fill moved at random by up to a share of its price, either way (rows), each share drawn several times (columns). What the total keeps of the luck of its fills.'
            : 'Each combination traded on the same days and the same signals, with its own account. The values are chosen on the first days; the last ones, held out, say whether the choice holds.'
      }
    >
      <QueryState isPending={sweepQuery.isPending} error={sweepQuery.error} hasData={!!sweep}>
        {sweep &&
          (() => {
            const verdict = choosing ? sweepVerdict(sweep, labels) : null
            const stressed = stress ? stressVerdict(sweep) : null
            const spread = noise ? noiseSentences(noise) : []
            return (
              <div className="flex flex-col gap-4">
                {verdict && (
                  <Alert tone={verdict.held === false ? 'warning' : 'neutral'}>
                    <AlertDescription>{verdict.sentence}</AlertDescription>
                  </Alert>
                )}
                {choosing && sweep.plateau && (
                  <Alert tone={sweep.plateau.knife_edge ? 'warning' : 'neutral'}>
                    <AlertDescription>
                      <ul className="flex flex-col gap-1">
                        {plateauSentences(sweep.plateau, sweep.axes, labels).map((sentence) => (
                          <li key={sentence}>{sentence}</li>
                        ))}
                      </ul>
                    </AlertDescription>
                  </Alert>
                )}
                {stressed && (
                  <Alert tone={stressed.holds === false ? 'warning' : 'neutral'}>
                    <AlertDescription>{stressed.sentence}</AlertDescription>
                  </Alert>
                )}
                {spread.length > 0 && (
                  <Alert tone="neutral">
                    <AlertDescription>
                      <ul className="flex flex-col gap-1">
                        {spread.map((sentence) => (
                          <li key={sentence}>{sentence}</li>
                        ))}
                      </ul>
                    </AlertDescription>
                  </Alert>
                )}
                <div className="flex flex-wrap gap-2" role="group" aria-label="Figure shown">
                  {METRICS.map((entry) => (
                    <Button key={entry.id} size="sm" variant={entry.id === metric.id ? 'primary' : 'outline'} aria-pressed={entry.id === metric.id} onClick={() => setMetricId(entry.id)}>
                      {entry.label}
                    </Button>
                  ))}
                </div>
                {choosing && (
                  <div className="flex flex-wrap gap-2" role="group" aria-label="Days shown">
                    {PARTS.map((entry) => (
                      <Button key={entry.id} size="sm" variant={entry.id === part ? 'primary' : 'outline'} aria-pressed={entry.id === part} onClick={() => setPart(entry.id)}>
                        {entry.label}
                      </Button>
                    ))}
                  </div>
                )}
                <SweepTable
                  sweep={sweep}
                  metric={metric}
                  part={part}
                  labels={labels}
                  marked={stress ? 0 : choosing ? verdict?.best : undefined}
                  markedLabel={stress ? 'As it was' : 'Best on the days to choose on'}
                  onPick={(cell) => cellRun.mutate(cell)}
                  disabled={cellRun.isPending}
                />
                <p className="text-xs text-muted-foreground">
                  {!choosing
                    ? 'All the days of the run, each trade as the whole stake.'
                    : sweep.held_out_from
                      ? `Days from ${formatDay(sweep.held_out_from)} are held out (the last ${Math.round(sweep.held_out * 100)} %).`
                      : 'Too few days to hold any out.'}{' '}
                  A click on a combination makes it a run of its own, set against random entries.
                </p>
                {cellRun.error && (
                  <p role="alert" className="text-sm text-negative">
                    {cellRun.error.message}
                  </p>
                )}
              </div>
            )
          })()}
      </QueryState>
    </Panel>
  )
}

/**
 * Whether choosing among a sweep's combinations would have worked: chosen
 * again window after window on the days before (walk-forward), and what the
 * number of combinations tried does to the best one's figures.
 */
export function ChoicePanel({ runId, summary, fields }: { runId: string; summary: BacktestSummary; fields: readonly BacktestField[] }) {
  const sweepQuery = useQuery({ queryKey: ['backtest-sweep', runId], queryFn: () => api.backtestSweep(runId), staleTime: Infinity })
  const sweep = sweepQuery.data
  const labels = Object.fromEntries(fields.map((field) => [field.name, field.label]))
  const trust = choiceTrust(summary)
  const walk = summary.walk_forward
  if (trust.length === 0 && walk === undefined) return null
  return (
    <Panel
      title="Would choosing have worked"
      description="The best of many combinations looks good by chance. These say whether choosing one would have held on days that had no say in it."
    >
      <div className="flex flex-col gap-4">
        {trust.map((entry) => (
          <Alert key={entry.sentence} tone={entry.doubtful ? 'warning' : 'neutral'}>
            <AlertDescription>{entry.sentence}</AlertDescription>
          </Alert>
        ))}
        {trust.length === 0 && <p className="text-sm text-muted-foreground">Too few days to measure how much choosing the best was fitting.</p>}
        {walk === null && <p className="text-sm text-muted-foreground">Too few days for one window of the walk-forward asked for.</p>}
        {walk && sweep && (
          <section aria-label="Walk-forward" className="flex min-w-0 flex-col gap-3">
            <h3 className="text-xs font-medium text-muted-foreground">Walk-forward</h3>
            <p className="text-sm leading-relaxed">{walkForwardSentence(walk, sweep.axes, labels)}</p>
            {(() => {
              const curves = walkForwardCurves(sweep, walk)
              return (
                <>
                  <CurvesLegend curves={curves} />
                  <CompareCurvesChart curves={curves} />
                </>
              )
            })()}
            <div className="overflow-x-auto">
              <table className="w-full whitespace-nowrap text-sm">
                <thead>
                  <tr className="text-xs text-muted-foreground">
                    <th scope="col" className="p-2 text-left font-medium">
                      Chosen on
                    </th>
                    <th scope="col" className="p-2 text-left font-medium">
                      Kept on
                    </th>
                    <th scope="col" className="p-2 text-left font-medium">
                      Chosen
                    </th>
                    <th scope="col" className="p-2 text-right font-medium">
                      Then
                    </th>
                    <th scope="col" className="p-2 text-right font-medium">
                      After
                    </th>
                    <th scope="col" className="p-2 text-right font-medium">
                      Its place after
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {walk.windows.map((window) => (
                    <tr key={window.test[0]} className="border-t border-border/50">
                      <td className="p-2 whitespace-nowrap">{daysRange(window.train)}</td>
                      <td className="p-2 whitespace-nowrap">{daysRange(window.test)}</td>
                      <td className="p-2 tabular-nums">
                        {(window.values ?? []).map((value, index) => `${axisName(sweep.axes[index], labels).toLowerCase()} ${String(value)}`).join(', ')}
                      </td>
                      <td className="p-2 text-right tabular-nums">{formatPercent(window.train_percent, true)}</td>
                      <td className="p-2 text-right tabular-nums">{formatPercent(window.test_percent, true)}</td>
                      <td className="p-2 text-right tabular-nums">
                        {window.test_rank} of {window.cells}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        )}
      </div>
    </Panel>
  )
}
