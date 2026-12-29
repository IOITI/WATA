// Backtests › a run › With and without: the run beside its twin, made again with a rule put on or taken off
// (GET /api/backtests/<run>/twins/<twin>). What the rule did first, trade by trade until a day parts ways; then the days,
// and everything again without the days that gave the idea.

import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Columns,
  formatDay,
  formatNumber,
  formatPercent,
  formatTime,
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
import { useId, useState } from 'react'
import { useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { ActionBadge } from '@/components/status'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { api, isNotFound } from '@/lib/api'
import type { TwinFigures, TwinMoved, TwinRow, TwinsBeside, TwinTrade } from '@/lib/types'

import { basisPoints, horizonLabel } from './edge'
import { RUN_NOT_FOUND } from './model'
import { RULE_TITLE, valuesSaid } from './ownRules'
import { BacktestsDisabled } from './parts'
import { RunPeekLink } from './RunPeek'
import { changedMost, daysSentences, groupLabel, leftOutSentence, limitSentences, partsSentences, sideLines, sideNames, withoutDaysSaid } from './twins'

const ROWS_SHOWN = 12

function Sides({ beside }: { beside: TwinsBeside }) {
  return (
    <Table aria-label="The two runs side by side" density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>The run</TableHeaderCell>
          <TableHeaderCell numeric>All days</TableHeaderCell>
          <TableHeaderCell numeric>Worst fall</TableHeaderCell>
          <TableHeaderCell numeric>Trades</TableHeaderCell>
          <TableHeaderCell numeric>Random runs beaten</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {sideLines(beside).map(({ label, side }) => (
          <TableRow key={side.run.id}>
            <TableCell>
              <RunPeekLink id={side.run.id} className="font-medium underline-offset-2 hover:underline">{label}</RunPeekLink>
              <span className="block max-w-72 truncate text-xs text-muted-foreground">{side.run.name}</span>
            </TableCell>
            <TableCell numeric><SignedValue value={side.total_percent} kind="percent" /></TableCell>
            <TableCell numeric>{formatPercent(side.worst_drawdown, true)}</TableCell>
            <TableCell numeric>{formatNumber(side.trades)}</TableCell>
            <TableCell numeric>{side.repetitions ? formatPercent(side.random_beaten, false, 0) : '—'}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Said({ sentences }: { sentences: readonly string[] }) {
  return (
    <ul className="flex flex-col gap-1.5 text-sm">
      {sentences.map((sentence) => <li key={sentence}>{sentence}</li>)}
    </ul>
  )
}

/** How the asset moved after the entries a limit kept and those it left out, before any exit. */
function LeftOut({ edge }: { edge: NonNullable<TwinFigures['edge']> }) {
  const cells = (moved: TwinMoved) => (
    <>
      <TableCell numeric>{moved.signals}</TableCell>
      <TableCell numeric>{basisPoints(moved.mean_bp)}</TableCell>
      <TableCell numeric>{formatPercent(moved.hit_rate, false, 0)}</TableCell>
    </>
  )
  return (
    <div className="flex flex-col gap-3">
      <p className="text-sm">{leftOutSentence(edge)}</p>
      <Table aria-label="The moves after its entries, kept and left out" density="compact">
        <TableHead>
          <TableRow>
            <TableHeaderCell>After the signal</TableHeaderCell>
            <TableHeaderCell numeric>Kept</TableHeaderCell>
            <TableHeaderCell numeric>Their move</TableHeaderCell>
            <TableHeaderCell numeric>Right</TableHeaderCell>
            <TableHeaderCell numeric>Left out</TableHeaderCell>
            <TableHeaderCell numeric>Their move</TableHeaderCell>
            <TableHeaderCell numeric>Right</TableHeaderCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {edge.horizons.map((row) => (
            <TableRow key={row.minutes}>
              <TableCell>{horizonLabel(row.minutes)}</TableCell>
              {cells(row.kept)}
              {cells(row.left_out)}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

/** What the rule did, on every day or without those that gave the idea. */
function Figures({ figures, beside }: { figures: TwinFigures; beside: TwinsBeside }) {
  return (
    <>
      {figures.edge && (
        <Panel title="What were the entries it left out worth?" description="How the index moved after them, before any exit and whatever the turbos did: the question to answer first. Every entry the limit left out, those the other run would not have made either included.">
          <LeftOut edge={figures.edge} />
        </Panel>
      )}
      <Columns>
        <Panel title={beside.rule === 'two_parts' ? 'Where it helped, and where it cost' : 'What it changed of the trades'} description="Trade by trade, paired by the signal that opened them.">
          <Said sentences={beside.rule === 'two_parts' ? partsSentences(figures.trades) : limitSentences(figures.trades, beside.as)} />
        </Panel>
        <Panel title="Day by day" description="Each session as a whole, whatever became of its trades.">
          <Said sentences={daysSentences(figures.days, beside)} />
        </Panel>
      </Columns>
    </>
  )
}

function Made({ trade, runId, day }: { trade: TwinTrade | null; runId: string; day: string }) {
  if (!trade) return <span className="text-muted-foreground">No trade</span>
  return (
    <>
      <TextLink href={`/backtests/${runId}/days/${day}?trade=${trade.trade}`}><SignedValue value={trade.percent} kind="percent" /></TextLink>
      <span className="block text-xs text-muted-foreground">
        {formatNumber(trade.units)} × {trade.price}, {trade.exit}{trade.in_two_parts ? ', in two parts' : ''}
      </span>
    </>
  )
}

function Trades({ beside }: { beside: TwinsBeside }) {
  const { timezone } = useSession()
  const [order, setOrder] = useState<'changed' | 'time'>('changed')
  const [all, setAll] = useState(false)
  const table = useId()
  const names = sideNames(beside)
  const rows: readonly TwinRow[] = order === 'changed' ? changedMost(beside.rows) : beside.rows
  const shown = all ? rows : rows.slice(0, ROWS_SHOWN)
  return (
    <Panel
      title="The trades"
      description="Once a day parts ways its trades are no longer the same ones: they are shown, and set beside nothing."
      action={<SegmentedControl label="Which trades" size="sm" value={order} onChange={setOrder} options={[{ value: 'changed', label: 'Changed most' }, { value: 'time', label: 'All, in time order' }]} />}
    >
      {rows.length === 0 ? <p className="text-sm text-muted-foreground">The rule changed no trade that both runs made.</p> : (
        <div className="flex flex-col gap-3">
          <Table id={table} aria-label="Each trade in the two runs" density="compact">
            <TableHead>
              <TableRow>
                <TableHeaderCell>Signal</TableHeaderCell>
                <TableHeaderCell>{names.with}</TableHeaderCell>
                <TableHeaderCell>{names.without}</TableHeaderCell>
                <TableHeaderCell numeric>Difference</TableHeaderCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {shown.map((row) => (
                <TableRow key={`${row.at}-${row.action}-${row.with?.trade}-${row.without?.trade}`}>
                  <TableCell className="whitespace-nowrap">
                    {formatDay(row.day)} {formatTime(row.at, timezone)}
                    <span className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
                      <ActionBadge action={row.action} />
                      {row.group !== 'both' && groupLabel(row)}
                    </span>
                  </TableCell>
                  <TableCell className="min-w-40"><Made trade={row.with} runId={beside.with.run.id} day={row.day} /></TableCell>
                  <TableCell className="min-w-40"><Made trade={row.without} runId={beside.without.run.id} day={row.day} /></TableCell>
                  <TableCell numeric>{row.points === null || row.group === 'after' ? '—' : <SignedValue value={row.points} kind="percent" />}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {rows.length > ROWS_SHOWN && (
            <ShowMore shown={shown.length} total={rows.length} controls={table} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
          )}
        </div>
      )}
    </Panel>
  )
}

function Days({ beside }: { beside: TwinsBeside }) {
  const { timezone } = useSession()
  const [all, setAll] = useState(false)
  const shown = all ? beside.list : beside.list.slice(0, ROWS_SHOWN)
  const table = useId()
  const names = sideNames(beside)
  return (
    <Panel expandable title="The sessions" description="What each made of each session that both tested.">
      <div className="flex flex-col gap-3">
        <Table id={table} aria-label="Each session in the two runs" density="compact">
          <TableHead>
            <TableRow>
              <TableHeaderCell>Session</TableHeaderCell>
              <TableHeaderCell numeric>{names.with}</TableHeaderCell>
              <TableHeaderCell numeric>{names.without}</TableHeaderCell>
              <TableHeaderCell numeric>Difference</TableHeaderCell>
              <TableHeaderCell>Parted ways</TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {shown.map((day) => (
              <TableRow key={day.day}>
                <TableCell>{formatDay(day.day)}</TableCell>
                <TableCell numeric><SignedValue value={day.with} kind="percent" /></TableCell>
                <TableCell numeric><SignedValue value={day.without} kind="percent" /></TableCell>
                <TableCell numeric><SignedValue value={day.difference} kind="percent" /></TableCell>
                <TableCell>{day.parted_at ? `From ${formatTime(day.parted_at, timezone)}` : <span className="text-muted-foreground">No</span>}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {beside.list.length > ROWS_SHOWN && (
          <ShowMore shown={shown.length} total={beside.list.length} controls={table} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
        )}
      </div>
    </Panel>
  )
}

function Beside({ beside }: { beside: TwinsBeside }) {
  const apart = beside.without_motivating
  const [view, setView] = useState<'all' | 'apart'>('all')
  const figures = apart && view === 'apart' ? apart : beside
  return (
    <>
      {beside.assumed.map((model) => (
        <Alert key={model.id} tone="warning">
          <AlertTitle>{model.name} is a model</AlertTitle>
          <AlertDescription>{model.said}</AlertDescription>
        </Alert>
      ))}
      {beside.notes.length > 0 && (
        <Alert tone="neutral">
          <AlertTitle>Before reading it</AlertTitle>
          <AlertDescription>{beside.notes.join(' ')}</AlertDescription>
        </Alert>
      )}
      <Panel bar title="The two runs" description={valuesSaid(beside.rule, beside.values)}>
        <div className="flex flex-col gap-3">
          <Sides beside={beside} />
          <p className="text-sm text-muted-foreground">
            {beside.other_rule ? `${RULE_TITLE[beside.other_rule]} are on in both: this says nothing of the two rules together. ` : ''}
            WATA trades by neither of these rules.
          </p>
        </div>
      </Panel>
      {apart && (
        <SegmentedControl
          label="On which sessions"
          value={view}
          onChange={setView}
          options={[{ value: 'all', label: 'Every session' }, { value: 'apart', label: withoutDaysSaid(apart.left_out) }]}
        />
      )}
      <Figures figures={figures} beside={beside} />
      <Trades beside={beside} />
      <Days beside={beside} />
    </>
  )
}

export function TwinPage() {
  const { runId = '', twinId = '' } = useParams()
  const { backtests_enabled: enabled } = useSession()
  const query = useQuery({ queryKey: ['run-twin', runId, twinId], queryFn: () => api.twinsBeside(runId, twinId), enabled, retry: false })
  if (isNotFound(query.error)) return <NotFoundState {...RUN_NOT_FOUND} />
  const beside = query.data
  const base = beside ? (beside.with.run.id === beside.base ? beside.with : beside.without).run : null
  const twin = beside ? (beside.with.run.id === beside.twin ? beside.with : beside.without).run : null
  const subject = twin ? { kind: 'run' as const, id: twin.id, label: twin.name } : null
  return (
    <>
      <PageHeader
        title="With and without"
        description={beside ? `${RULE_TITLE[beside.rule]}, ${formatDay(beside.from)} to ${formatDay(beside.to)}: nothing else changed.` : undefined}
        parents={[{ label: base?.name ?? 'The run', href: `/backtests/${runId}` }]}
        actions={subject ? <AskAgentLink subject={subject} /> : undefined}
      />
      {!enabled ? <BacktestsDisabled /> : (
        <QueryState query={query} className="flex flex-col gap-6">
          {(shown) => <Beside beside={shown} />}
        </QueryState>
      )}
      {subject && <AgentSheet subject={subject} />}
    </>
  )
}
