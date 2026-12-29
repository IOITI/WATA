// Backtests › a run › Bar sizes: the same run on bars of other sizes, side by side (GET /api/backtests/<run>/sizes). The
// edge of the entries first; then whether the size that did best on the earlier days goes on doing so, whether its
// neighbours do as well, whether another size takes the same trades, and what each made of each kind of session.

import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  Button,
  ChartLegend,
  cn,
  EmptyState,
  formatDay,
  formatNumber,
  formatPercent,
  Hint,
  Matrix,
  PageHeader,
  Panel,
  QueryState,
  SegmentedControl,
  ShowMore,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'
import type { BadgeTone, CheckState } from 'ioiti-ui'
import { Layers } from 'lucide-react'
import { useId, useMemo, useState } from 'react'
import { useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { CompareCurvesChart } from '@/components/charts/PerformanceCharts'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { ExperimentDialog } from '@/features/failures/ExperimentDialog'
import { APART, cellLine, cellSentence, columnLabel, matrixSentence, signedPercent, SHAPE_LABELS, SIZE_LABELS } from '@/features/marketDays/marketDays'
import { api, isNotFound } from '@/lib/api'
import type { MarketDayMatrix, RunSizes, SizeRow, SizesCompared } from '@/lib/types'

import { isActive, RUN_NOT_FOUND } from './model'
import { BacktestsDisabled, StateBadge } from './parts'
import { RunPeekLink } from './RunPeek'
import { SizesDialog } from './SizesDialog'
import { choiceSentences, coloured, costsSaid, drawnFirst, edgeSaid, namesOf, sameSaid, sizeCurves, sizeName, sizesExperiment, toggled, trialsSaid } from './sizes'

const EVERY_MS = 5_000
const DAYS_SHOWN = 15
const VERDICT: Record<CheckState, { tone: BadgeTone; label: string }> = {
  pass: { tone: 'success', label: 'Passes' },
  open: { tone: 'neutral', label: 'Not checked whole' },
  fail: { tone: 'danger', label: 'Fails' },
}

function SizeCell({ size }: { size: SizeRow }) {
  return (
    <TableCell>
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <RunPeekLink id={size.run.id} className="font-medium underline-offset-2 hover:underline">{sizeName(size.bars)}</RunPeekLink>
        {size.base && <Badge tone="neutral" variant="outline">The run’s own</Badge>}
        {size.run.status.state !== 'done' && <StateBadge status={size.run.status} />}
        {size.assumed.map((model) => (
          <Hint key={model.id} content={model.said}>
            <Badge tone="warning" variant="outline">{model.name}</Badge>
          </Hint>
        ))}
      </span>
    </TableCell>
  )
}

/** A figure, and under it what goes with it. */
function Figure({ value, under, className }: { value: React.ReactNode; under?: React.ReactNode; className?: string }) {
  return (
    <TableCell numeric className={cn('whitespace-nowrap', className)}>
      {value}
      {under && <span className="block text-xs text-muted-foreground">{under}</span>}
    </TableCell>
  )
}

function SizesTable({ sizes }: { sizes: readonly SizeRow[] }) {
  return (
    <Table aria-label="The sizes side by side" density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Bars</TableHeaderCell>
          <TableHeaderCell>Edge of its entries</TableHeaderCell>
          <TableHeaderCell numeric>A day</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
          <TableHeaderCell numeric>All days</TableHeaderCell>
          <TableHeaderCell numeric>Random runs beaten</TableHeaderCell>
          <TableHeaderCell numeric>Costs a trade</TableHeaderCell>
          <TableHeaderCell>Can it be believed?</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody live>
        {sizes.map((size) => {
          const { figures } = size
          if (!figures) {
            return (
              <TableRow key={size.run.id}>
                <SizeCell size={size} />
                <TableCell colSpan={7} className="text-muted-foreground">
                  {isActive(size.run.status.state) ? 'Its figures come once it is done.' : (size.run.status.error ?? 'It left no result.')}
                </TableCell>
              </TableRow>
            )
          }
          const edge = edgeSaid(figures.edge)
          const costs = costsSaid(figures.costs)
          const verdict = size.judged ? VERDICT[size.judged.verdict.tone] : null
          return (
            <TableRow key={size.run.id}>
              <SizeCell size={size} />
              <TableCell className="whitespace-nowrap">
                <span className={cn(figures.edge.tone === 'edge' && 'font-medium')}>{edge.label}</span>
                {edge.detail && <span className="block text-xs text-muted-foreground">{edge.detail}</span>}
              </TableCell>
              <Figure value={`${formatNumber(figures.bars_a_day, 0)} bars`} under={`${formatNumber(figures.signals_a_day, 1)} signals`} />
              <Figure value={formatNumber(figures.trades)} under={<><SignedValue value={figures.per_trade_percent} kind="percent" /> each</>} />
              <Figure value={<SignedValue value={figures.total_percent} kind="percent" />} under={`worst fall ${formatPercent(figures.worst_drawdown, true)}`} />
              <Figure value={formatPercent(figures.random_beaten, false, 0)} />
              <TableCell numeric className="whitespace-nowrap">
                {costs ? (
                  <Hint content={costs.detail}>
                    <span className="underline decoration-dotted underline-offset-4">{costs.total}</span>
                  </Hint>
                ) : '—'}
              </TableCell>
              <TableCell>
                {verdict && size.judged ? (
                  <Hint content={size.judged.verdict.sentence}>
                    <TextLink href={`/backtests/${size.run.id}#verdict`}><Badge tone={verdict.tone}>{verdict.label}</Badge></TextLink>
                  </Hint>
                ) : '—'}
              </TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}

function Choices({ compared, name }: { compared: SizesCompared; name: (label: string) => string }) {
  return (
    <div className="flex flex-col gap-4">
      {compared.choices.length === 0 && (
        <p className="text-sm text-muted-foreground">Two sizes of one kind are needed to choose between: a range and a length of time are not steps from one another.</p>
      )}
      {compared.choices.map((choice) => (
        <p key={choice.bars} className="text-sm">{choiceSentences(choice, compared, name).join(' ')}</p>
      ))}
      <Table aria-label="Chosen on the earlier days, read on the later ones" density="compact">
        <TableHead>
          <TableRow>
            <TableHeaderCell>Bars</TableHeaderCell>
            <TableHeaderCell numeric>{compared.held_out_from ? `Before ${formatDay(compared.held_out_from)}` : 'Every day'}</TableHeaderCell>
            <TableHeaderCell numeric>{compared.held_out_from ? `From ${formatDay(compared.held_out_from)}, held out` : 'Held out'}</TableHeaderCell>
            <TableHeaderCell numeric>
              <Hint content="How sure its daily results are above zero once the luck of the best of so many sizes is taken off. 95 % is asked for.">
                <span className="underline decoration-dotted underline-offset-4">Sure of it, after the tries</span>
              </Hint>
            </TableHeaderCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {compared.sizes.map((size) => (
            <TableRow key={size.label}>
              <TableCell className="font-medium">{name(size.label)}</TableCell>
              <TableCell numeric><SignedValue value={size.earlier_percent} kind="percent" /></TableCell>
              <TableCell numeric>{size.later_percent === null ? '—' : <SignedValue value={size.later_percent} kind="percent" />}</TableCell>
              <TableCell numeric>
                {size.deflated_sharpe ? formatPercent(size.deflated_sharpe.probability * 100, false, 0) : <span className="text-muted-foreground">Under 20 days</span>}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <p className="text-sm text-muted-foreground">{trialsSaid(compared)}</p>
    </div>
  )
}

function Curves({ sizes, held }: { sizes: readonly SizeRow[]; held: string | null }) {
  const done = sizes.filter((size) => size.run.status.state === 'done')
  const runs = useQueries({
    queries: done.map((size) => ({ queryKey: ['backtest', size.run.id], queryFn: () => api.backtest(size.run.id), staleTime: 60_000 })),
  })
  const [chosen, setChosen] = useState<string[] | null>(null)
  const all = sizeCurves(sizes, new Map(runs.flatMap((run) => (run.data?.summary?.curve ? [[run.data.id, run.data.summary.curve] as const] : []))))
  const drawn = chosen ?? drawnFirst(all)
  const curves = coloured(all, drawn)
  const shown = curves.filter((curve) => drawn.includes(curve.id))
  return (
    <QueryState queries={runs}>
      <div className="flex flex-col gap-3">
        <ChartLegend
          label="The sizes drawn"
          items={curves.map((curve) => ({
            label: curve.base ? `${curve.name}, the run’s own` : curve.name,
            color: curve.color,
            shape: 'line' as const,
            shown: drawn.includes(curve.id),
            value: formatPercent(curve.points.at(-1)?.value, true),
          }))}
          onToggle={(index) => setChosen(toggled(all, drawn, curves[index].id))}
        />
        <CompareCurvesChart curves={shown} marked={held ? { day: held, label: 'Held out from here' } : undefined} />
      </div>
    </QueryState>
  )
}

function SameTrades({ compared, name }: { compared: SizesCompared; name: (label: string) => string }) {
  const against = name(compared.against)
  const rows = compared.sizes.flatMap((size) => (size.same_trades ? [{ label: size.label, same: size.same_trades }] : []))
  if (rows.length === 0) return <p className="text-sm text-muted-foreground">The run they were made from has no result to set them against.</p>
  return (
    <Table aria-label={`Their trades against those of ${against}`} density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Bars</TableHeaderCell>
          <TableHeaderCell>Trades of {against}</TableHeaderCell>
          <TableHeaderCell numeric>Taken by both</TableHeaderCell>
          <TableHeaderCell numeric>Its other trades</TableHeaderCell>
          <TableHeaderCell numeric>Those of {against} it did not take</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map(({ label, same }) => {
          const said = sameSaid(same)
          const each = (value: number | null) => (value === null ? '—' : <SignedValue value={value} kind="percent" />)
          return (
            <TableRow key={label}>
              <TableCell className="font-medium">{name(label)}</TableCell>
              <TableCell>
                {said.label}
                {said.detail && <span className="block text-xs text-muted-foreground">{said.detail}</span>}
              </TableCell>
              <Figure value={each(same.paired_mean.own)} under={<>{each(same.paired_mean.against)} on {against}</>} />
              <Figure value={each(same.alone.own_mean)} under={`${same.alone.own} of them`} />
              <Figure value={each(same.alone.against_mean)} under={`${same.alone.against} of them`} />
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}

function KindMatrix({ matrix, by, name }: { matrix: MarketDayMatrix; by: string; name: (label: string) => string }) {
  const cellOf = (row: string, column: string) => matrix.rows.find((one) => one.configuration === row)?.cells.find((cell) => cell.column === column)
  return (
    <>
      <Matrix
        aria-label={`The sizes by ${by}`}
        corner="Bars"
        rows={matrix.rows.map((row) => ({ id: row.configuration, label: name(row.configuration) }))}
        columns={matrix.columns.map((column) => ({ id: column, label: columnLabel(column) }))}
        value={(row, column) => (cellOf(row, column)?.n ? cellOf(row, column)?.mean : null)}
        format={(value) => signedPercent(value)}
        detail={(row, column) => {
          const cell = cellOf(row, column)
          return cell && cellLine(cell)
        }}
        isCellMuted={(row, column) => cellOf(row, column)?.few ?? false}
        marked={matrix.rows.flatMap((row) => row.cells.filter((cell) => cell.marked).map((cell) => ({ row: row.configuration, column: cell.column, label: APART })))}
        cellHint={(row, column) => {
          const cell = cellOf(row, column)
          return cell && cellSentence(cell, name(row), matrix.minimum)
        }}
      />
      <p className="text-sm text-muted-foreground">{matrixSentence(matrix)} A kind is known after the close: it explains, and it chooses nothing.</p>
    </>
  )
}

function DayMatrix({ compared, name }: { compared: SizesCompared; name: (label: string) => string }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const newest = useMemo(() => [...compared.by_day].reverse(), [compared.by_day])
  const shown = all ? newest : newest.slice(0, DAYS_SHOWN)
  const place = new Map(compared.sizes.map((size, index) => [size.label, index]))
  const rows = new Map(newest.map((day) => [day.day, day]))
  return (
    <div className="flex flex-col gap-4">
      <div id={id}>
        <Matrix
          aria-label="What each size made of each session"
          corner="Session"
          rows={shown.map((day) => {
            const kind = [day.shape && SHAPE_LABELS[day.shape], day.size && SIZE_LABELS[day.size].toLowerCase()].filter(Boolean).join(', ')
            return {
              id: day.day,
              label: formatDay(day.day),
              header: (
                <span className="flex flex-col py-0.5 font-normal">
                  <span className="whitespace-nowrap">{formatDay(day.day)}</span>
                  {kind && <span className="text-xs text-muted-foreground">{kind}</span>}
                </span>
              ),
            }
          })}
          columns={compared.sizes.map((size) => ({ id: size.label, label: name(size.label) }))}
          value={(day, size) => rows.get(day)?.values[place.get(size) ?? 0]}
          format={(value) => signedPercent(value)}
        />
      </div>
      {newest.length > DAYS_SHOWN && (
        <ShowMore shown={shown.length} total={newest.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
      )}
    </div>
  )
}

const VIEWS = [{ value: 'shape', label: 'By shape' }, { value: 'size', label: 'By size' }, { value: 'day', label: 'Session by session' }] as const

function Sessions({ compared, name }: { compared: SizesCompared; name: (label: string) => string }) {
  const [view, setView] = useState<(typeof VIEWS)[number]['value']>('shape')
  return (
    <Panel
      title="On which sessions"
      description="A size that only does better on one kind of session is worth less than one that does everywhere."
      action={<SegmentedControl label="How its sessions are shown" size="sm" value={view} onChange={setView} options={[...VIEWS]} />}
    >
      <div className="flex flex-col gap-3">
        {view === 'day' ? <DayMatrix compared={compared} name={name} />
          : <KindMatrix matrix={view === 'shape' ? compared.by_shape : compared.by_size} by={view === 'shape' ? 'shape of session' : 'size of session'} name={name} />}
      </div>
    </Panel>
  )
}

function Family({ found, onTry }: { found: RunSizes; onTry: () => void }) {
  const name = useMemo(() => namesOf(found.sizes), [found.sizes])
  const { compared } = found
  if (found.sizes.length < 2) {
    return (
      <EmptyState
        icon={<Layers />}
        title="On no other size yet"
        description="Make this run again on smaller or larger bars, with nothing else changed, to see whether its entries only work on this one."
        actions={found.base && <Button size="sm" onClick={onTry}>Try other sizes</Button>}
      />
    )
  }
  return (
    <>
      {found.experiment ? (
        <p className="text-sm text-muted-foreground">
          Each size is a try of the experiment <TextLink href="/backtests/experiments">{found.experiment.title}</TextLink>.
        </p>
      ) : (
        <Alert tone="neutral">
          <AlertDescription>This run is of no open experiment: its sizes are only counted against one another, not with what was tried before them.</AlertDescription>
        </Alert>
      )}
      <Panel bar title="Size by size" description="The edge of the entries first: it does not depend on the exits, nor on the turbos.">
        <div className="flex flex-col gap-3">
          <SizesTable sizes={found.sizes} />
          <p className="text-sm text-muted-foreground">
            The script’s inputs are the same on every size: a length of 20 bars covers less time on smaller ones. Tuning them for a size is a sweep of its run, and counts as more tries.
          </p>
        </div>
      </Panel>
      {compared ? (
        <>
          <Panel title="Would the best one have been chosen?" description="Chosen on the earlier days, then read on the last ones, which chose nothing.">
            <Choices compared={compared} name={name} />
          </Panel>
          <Panel expandable title="Day after day" description="In percent, each day applied on the one before.">
            <Curves sizes={found.sizes} held={compared.held_out_from} />
          </Panel>
          <Panel title="Are they the same trades?" description="A size that takes the same entries a little sooner or later is not another idea. The mean of the trades of each group.">
            <SameTrades compared={compared} name={name} />
          </Panel>
          <Sessions compared={compared} name={name} />
        </>
      ) : (
        <p className="text-sm text-muted-foreground">They are set side by side once two of them are done.</p>
      )}
    </>
  )
}

export function SizesPage() {
  const { runId = '' } = useParams()
  const { backtests_enabled: enabled } = useSession()
  const client = useQueryClient()
  const [opening, setOpening] = useState<'sizes' | 'experiment' | null>(null)
  const [opened, setOpened] = useState<string | null>(null)
  const query = useQuery({
    queryKey: ['run-sizes', runId],
    queryFn: () => api.runSizes(runId),
    enabled,
    refetchInterval: ({ state }) => (state.data?.sizes.some((size) => isActive(size.run.status.state)) ? EVERY_MS : false),
  })
  if (isNotFound(query.error)) return <NotFoundState {...RUN_NOT_FOUND} />
  const found = query.data
  const base = found?.base ?? runId
  const working = found?.sizes.some((size) => isActive(size.run.status.state)) ?? false
  const subject = found ? { kind: 'sizes' as const, id: base, label: found.name } : null
  return (
    <>
      <PageHeader
        title="Bar sizes"
        description="The same backtest on smaller and larger bars, nothing else changed."
        parents={[{ label: found?.name ?? 'The run', href: `/backtests/${base}` }]}
        actions={
          found && subject ? (
            <>
              <AskAgentLink subject={subject} />
              {found.base && found.sizes.length > 1 && (
                <Hint content={found.held >= found.most ? `${found.most} sizes at most, the run’s own included` : undefined} wrap={found.held >= found.most}>
                  <Button size="sm" disabled={found.held >= found.most} leftIcon={<Layers aria-hidden className="size-3.5" />} onClick={() => setOpening('sizes')}>
                    Try other sizes
                  </Button>
                </Hint>
              )}
            </>
          ) : undefined
        }
      />
      {!enabled ? <BacktestsDisabled /> : (
        <QueryState query={query} every={working ? EVERY_MS : undefined} className="flex flex-col gap-6">
          {(shown) => <Family found={shown} onTry={() => setOpening('sizes')} />}
        </QueryState>
      )}
      {found && opening === 'sizes' && (
        <SizesDialog runId={base} experiment={opened} onClose={() => setOpening(null)} onExperiment={() => setOpening('experiment')} />
      )}
      {found && opening === 'experiment' && (
        <ExperimentDialog
          title="An experiment on bar sizes"
          initial={sizesExperiment(found.name)}
          onOpened={setOpened}
          onClose={() => {
            void client.invalidateQueries({ queryKey: ['experiments'] })
            setOpening('sizes')
          }}
        />
      )}
      {subject && <AgentSheet subject={subject} />}
    </>
  )
}
