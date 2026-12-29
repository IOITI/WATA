import { useQuery } from '@tanstack/react-query'
import {
  AdvancedDataTable,
  Alert,
  AlertDescription,
  Badge,
  Button,
  FilterBar,
  formatDay,
  formatNumber,
  formatPercent,
  Panel,
  QueryState,
  Select,
  useDescribeError,
} from 'ioiti-ui'
import type { ColumnDef } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'

import { api } from '@/lib/api'
import type { Experiment, ForwardCheck } from '@/lib/types'

import { CandidateLink } from './CandidateLink'
import { ENDED_SAID, forwardCheckPath, forwardLabel, forwardTone, reasonsSaid } from './experiments'

const COLUMNS: ColumnDef<ForwardCheck>[] = [
  {
    id: 'experiment',
    header: 'Conclusion',
    accessorFn: (row) => `${row.title ?? ''} ${row.family ?? ''}`,
    sortable: true,
    cell: ({ row }) => (
      <div className="min-w-0 max-w-[26rem] whitespace-normal">
        <Link to={forwardCheckPath(row.id)} className="font-medium underline-offset-2 hover:underline">
          {row.title ?? row.experiment}
        </Link>
        <p className="text-xs text-muted-foreground">
          {row.family} · candidate{' '}
          <CandidateLink id={row.candidate} />
        </p>
      </div>
    ),
  },
  {
    id: 'from',
    header: 'Judged from',
    accessorKey: 'start',
    sortable: true,
    cell: ({ row }) => (
      <div className="whitespace-nowrap">
        {formatDay(row.start)}
        <p className="text-xs text-muted-foreground">
          {row.days_tested} day{row.days_tested === 1 ? '' : 's'} judged
        </p>
      </div>
    ),
  },
  {
    id: 'trades',
    header: 'Trades',
    accessorFn: (row) => row.judgement?.n ?? 0,
    sortable: true,
    cell: ({ row }) => <span className="tabular-nums">{formatNumber(row.judgement?.n ?? 0)}</span>,
  },
  {
    id: 'result',
    header: 'Result',
    accessorFn: (row) => row.judgement?.cumulative ?? null,
    sortable: true,
    cell: ({ row }) => (row.judgement ? <span className="tabular-nums">{formatPercent(row.judgement.cumulative, true)}</span> : '—'),
  },
  {
    id: 'verdict',
    header: 'On later days',
    accessorFn: (row) => forwardLabel(row.judgement?.verdict ?? null),
    sortable: true,
    filterable: true,
    cell: ({ row }) => (
      <div className="min-w-0 max-w-80 whitespace-normal">
        <Badge tone={forwardTone(row.judgement?.verdict ?? null)}>{forwardLabel(row.judgement?.verdict ?? null)}</Badge>
        {row.judgement && 'reasons' in row.judgement && row.judgement.reasons[0] && (
          <p className="mt-1 text-xs text-muted-foreground">{reasonsSaid(row.judgement.reasons.slice(0, 1))}</p>
        )}
      </div>
    ),
  },
  {
    id: 'state',
    header: 'State',
    accessorFn: (row) => (row.state === 'active' ? 'Running' : 'Ended'),
    sortable: true,
    filterable: true,
    cell: ({ row }) =>
      row.state === 'active' ? (
        <Badge tone="success" dot>
          Running
        </Badge>
      ) : (
        <div className="whitespace-nowrap">
          <Badge tone="neutral">Ended</Badge>
          {row.why && <p className="mt-1 text-xs text-muted-foreground">{ENDED_SAID[row.why]}</p>}
        </div>
      ),
  },
]

/** What of an experiment can be judged on later days: its runs of one combination, and its portfolios. */
const judgeable = (experiment: Experiment) => experiment.runs.filter((run) => run.kind === 'run' || run.kind === 'portfolio')

/** The concluded experiments a forward check may be started for: those without one running, with a run of their own. */
function startable(experiments: Experiment[], checks: ForwardCheck[]): Experiment[] {
  const running = new Set(checks.filter((check) => check.state === 'active').map((check) => check.experiment))
  return experiments.filter((entry) => entry.verdict !== null && !running.has(entry.id) && judgeable(entry).length > 0)
}

/** A concluded experiment's run judged on the days after it, at the operator's word: one concluded before forward checks, or stopped. */
function StartCheck({ experiments, checks, full }: { experiments: Experiment[]; checks: ForwardCheck[]; full: boolean }) {
  const describe = useDescribeError()
  const offered = useMemo(() => startable(experiments, checks), [experiments, checks])
  const [experimentId, setExperimentId] = useState('')
  const [candidate, setCandidate] = useState('')
  const chosen = offered.find((entry) => entry.id === experimentId) ?? null
  const runs = chosen ? judgeable(chosen) : []
  const start = useAction({
    mutationFn: api.startForwardCheck,
    invalidates: [['forward-checks'], ['experiments']],
    failure: 'inline',
    onSuccess: () => {
      setExperimentId('')
      setCandidate('')
    },
  })
  if (offered.length === 0) return null
  return (
    <Panel
      title="Judge a conclusion on later days"
      description="A kept conclusion starts its forward check by itself. One concluded before, or stopped, can be judged here: its run asked again each evening on the days after the latest its family had seen."
    >
      <FilterBar align="end">
        <label className="flex w-full flex-col gap-1 text-xs sm:w-72">
          <span className="text-text-secondary">Experiment</span>
          <Select
            value={experimentId}
            onChange={(event) => {
              setExperimentId(event.target.value)
              setCandidate('')
            }}
            options={[{ value: '', label: 'Choose a conclusion…' }, ...offered.map((entry) => ({ value: entry.id, label: entry.title }))]}
          />
        </label>
        <label className="flex w-full flex-col gap-1 text-xs sm:w-64">
          <span className="text-text-secondary">Its run to judge</span>
          <Select
            value={candidate}
            disabled={!chosen}
            onChange={(event) => setCandidate(event.target.value)}
            options={[{ value: '', label: chosen ? 'Choose one of its runs…' : '—' }, ...runs.map((run) => ({ value: run.run, label: run.kind === 'portfolio' ? `Portfolio ${run.run}` : run.run }))]}
          />
        </label>
        <Button
          size="sm"
          disabled={!experimentId || !candidate || full}
          pending={start.isPending}
          onClick={() => start.mutate({ experiment: experimentId, candidate })}
        >
          Start its forward check
        </Button>
      </FilterBar>
      {full && <p className="mt-2 text-xs text-muted-foreground">Ten checks run already: one must end, or be stopped, first.</p>}
      {start.error && (
        <Alert tone="danger" className="mt-3">
          <AlertDescription>{describe(start.error)}</AlertDescription>
        </Alert>
      )}
    </Panel>
  )
}

/** Every forward check: each kept conclusion judged on the days after it, which no run of its family had seen. */
export function ForwardBoard({ experiments }: { experiments: Experiment[] }) {
  const checksQuery = useQuery({ queryKey: ['forward-checks'], queryFn: api.forwardChecks, refetchInterval: 60_000 })
  return (
    <QueryState query={checksQuery}>
      {(found) => (
        <div className="flex flex-col gap-6">
          <p className="text-sm text-muted-foreground">
            {found.active} running of {found.most} at most. Each kept conclusion&apos;s candidate is asked again each evening
            on the days after it, which no run of its family had seen, and judged by Edge Watch&apos;s model of it: as
            expected, on watch, broken, or better than expected. A portfolio is judged on its days, beside the member that
            had done best alone.
          </p>
          <AdvancedDataTable<ForwardCheck>
            title="Forward checks"
            searchPlaceholder="Search a conclusion…"
            emptyTitle="No forward check yet"
            emptyDescription="An experiment concluded kept, with the run it keeps, starts one: that run asked again each evening on the days after it."
            data={found.checks}
            columns={COLUMNS}
            getRowId={(row) => row.id}
            defaultPageSize={10}
            selectable={false}
          />
          <StartCheck experiments={experiments} checks={found.checks} full={found.active >= found.most} />
        </div>
      )}
    </QueryState>
  )
}
