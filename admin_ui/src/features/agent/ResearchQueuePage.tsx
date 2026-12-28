// AI agent › Research queue: the hypotheses the research autopilot works through (src/admin/research_queue.py), the
// operator's first in their order, then those research tasks left, a family tried long with nothing that held last.
// The operator files one, puts theirs in order by hand, takes a task's as theirs, drops one (with an Undo) or puts one
// back; each change is sent with the revision the page read (409 once the queue moved on).

import { useQuery } from '@tanstack/react-query'
import {
  AdvancedDataTable,
  Alert,
  AlertDescription,
  Badge,
  Button,
  ButtonLink,
  cn,
  FormDescription,
  FormItem,
  FormLabel,
  formatDateTime,
  Hint,
  Input,
  ItemList,
  PageHeader,
  Panel,
  QueryState,
  Dialog,
  SortableList,
  Textarea,
  useDescribeError,
  Views,
} from 'ioiti-ui'
import type { ColumnDef } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { Plus, RotateCcw, Trash2, UserCheck } from 'lucide-react'
import { useId, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import { useSessionRemoval } from '@/features/auth/useSessionRemoval'
import { RunPeekLink } from '@/features/backtests/RunPeek'
import { ApiError, api } from '@/lib/api'
import type { QueueDraft, QueueItem } from '@/lib/types'

import { claudeBy } from './claudeWork'
import {
  asYours,
  criteriaSaid,
  draftProblem,
  emptyDraft,
  filedBy,
  filedByTask,
  inGivenOrder,
  isYours,
  moveOf,
  parseDays,
  QUEUE_STATE,
  sourceRun,
  splitQueue,
} from './queueModel'
import { useAgentState } from './useConversation'

const QUEUE = [['research-queue']]
const NONE: QueueItem[] = []

/** What the operator changes of a hypothesis. */
interface QueueChange {
  item: QueueItem
  state?: 'waiting' | 'dropped'
  /** Its place among the others of theirs. */
  move?: number
  /** Theirs as the move leaves them, held on the page until the queue is read again. */
  order?: string[]
}

function errorText(error: Error | null, describe: (error: unknown) => string): string | null {
  if (error instanceof ApiError && error.status === 409) return `${error.message}.`
  return error ? describe(error) : null
}

/** A hypothesis of the operator's, filed last of theirs. */
function NewHypothesisDialog({ onClose }: { onClose: () => void }) {
  const id = useId()
  const describe = useDescribeError()
  const [draft, setDraft] = useState<QueueDraft>(emptyDraft)
  const [days, setDays] = useState('')
  const filled = { ...draft, motivated_by: parseDays(days) }
  const problem = draftProblem(filled)
  const save = useAction({
    mutationFn: () => api.addHypothesis(filled),
    invalidates: [['research-queue']],
    failure: 'inline',
    onSuccess: () => onClose(),
  })
  const change = (part: Partial<QueueDraft>) => setDraft((before) => ({ ...before, ...part }))
  return (
    <Dialog
      open
      onClose={save.isPending ? () => {} : onClose}
      title="A hypothesis to try"
      size="lg"
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          <Button size="sm" pending={save.isPending} disabled={!!problem} onClick={() => save.mutate()}>
            File it
          </Button>
        </>
      }
    >
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (!problem) save.mutate()
        }}
      >
        <FormItem>
          <FormLabel htmlFor={`${id}-title`}>Title</FormLabel>
          <Input id={`${id}-title`} value={draft.title} maxLength={120} placeholder="e.g. No entry in the open's first ten minutes"
            onChange={(event) => change({ title: event.target.value })} />
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-hypothesis`}>The hypothesis</FormLabel>
          <Textarea id={`${id}-hypothesis`} rows={4} value={draft.hypothesis} maxLength={2000}
            placeholder="What the data could refute: a run can say it is wrong."
            onChange={(event) => change({ hypothesis: event.target.value })} />
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-family`}>Family of ideas</FormLabel>
          <Input id={`${id}-family`} value={draft.family} maxLength={80} spellCheck={false} className="font-mono"
            placeholder="e.g. kernel-avg-vwap" onChange={(event) => change({ family: event.target.value })} />
          <FormDescription>
            One the experiment journal knows when the idea is the same: every try of a family counts against its later runs.
          </FormDescription>
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-rationale`}>What it comes from (optional)</FormLabel>
          <Textarea id={`${id}-rationale`} rows={3} value={draft.rationale ?? ''} maxLength={2000}
            onChange={(event) => change({ rationale: event.target.value || null })} />
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-days`}>The days it came from (optional)</FormLabel>
          <Input id={`${id}-days`} value={days} spellCheck={false} placeholder="2026-11-11, 2026-11-12"
            onChange={(event) => setDays(event.target.value)} />
          <FormDescription>A run of it is also judged without them: a result that needs them is not believed.</FormDescription>
        </FormItem>
        {problem && filled.title && <p className="text-xs text-muted-foreground">{problem}</p>}
        {save.error && (
          <Alert tone="danger" role="alert">
            <AlertDescription>{errorText(save.error, describe)}</AlertDescription>
          </Alert>
        )}
      </form>
    </Dialog>
  )
}

/** Where a hypothesis came from, and what the autopilot made of it. */
function ItemFacts({ item, timezone }: { item: QueueItem; timezone: string }) {
  const task = filedByTask(item)
  const claude = claudeBy(item.by)
  const run = sourceRun(item)
  return (
    <p className="text-xs text-muted-foreground">
      <Badge variant="outline" className="mr-1.5 font-mono">{item.family}</Badge>
      {task ? (
        <>
          Left by {claude && `${claude} in `}
          <Link className="underline underline-offset-2" to={`/agent/${encodeURIComponent(task)}`}>a research task</Link>
        </>
      ) : filedBy(item)}
      {run && (
        <>
          {' '}(<RunPeekLink id={run} className="font-mono underline underline-offset-2">{run}</RunPeekLink>)
        </>
      )}
      , {formatDateTime(item.created_at, timezone, false)}
      {item.criteria.length > 0 && <> · must show: {criteriaSaid(item.criteria)}</>}
      {item.motivated_by.length > 0 && <> · from {item.motivated_by.join(', ')}</>}
    </p>
  )
}

/** A hypothesis waiting: its place in the whole queue, what it says, and what can be done with it. */
function Waiting({ item, place, timezone, children }: { item: QueueItem; place: number; timezone: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
      <div className="flex min-w-0 gap-3">
        <span className="mt-0.5 w-5 shrink-0 text-right text-sm tabular-nums text-muted-foreground">{place}</span>
        <div className="min-w-0">
          <p className="font-medium">{item.title}</p>
          <p className="text-sm text-text-secondary">{item.hypothesis}</p>
          {item.rationale && <p className="text-xs text-muted-foreground">{item.rationale}</p>}
          <ItemFacts item={item} timezone={timezone} />
        </div>
      </div>
      <div className="flex shrink-0 justify-end gap-1">{children}</div>
    </div>
  )
}

export function ResearchQueuePage() {
  const { timezone } = useSession()
  const describe = useDescribeError()
  const state = useAgentState()
  const queue = useQuery({ queryKey: ['research-queue'], queryFn: api.researchQueue })
  const [adding, setAdding] = useState(false)
  const revision = queue.data?.revision ?? ''
  // One change after the other: one made while another is on its way (a hypothesis moved twice by the keys) is sent with
  // the revision that one gives. Refused (409, the queue changed meanwhile), neither is made, and the queue is read again.
  const onItsWay = useRef<{ change: QueueChange; made: Promise<{ revision: string }> } | null>(null)
  // The order just given to the operator's, until the queue is read again: they do not go back to it for a moment.
  const [given, setGiven] = useState<string[] | null>(null)
  const sent = {
    mutationFn: (change: QueueChange) => {
      const { item, state, move } = change
      const made = (onItsWay.current?.made ?? Promise.resolve({ revision }))
        .then((read) => api.changeHypothesis(item.id, read.revision, { state, move }))
      onItsWay.current = { change, made }
      return made
    },
    invalidates: QUEUE,
    invalidatesOnFailure: QUEUE,
    // Once read again, however it ended.
    onSettled: (_: unknown, __: Error | null, change: QueueChange) => {
      if (onItsWay.current?.change === change) onItsWay.current = null
      setGiven((order) => (order === change.order ? null : order))
    },
  }
  const change = useAction({ ...sent, failure: 'inline' })
  // Its failure said in a toast, as the drop is: the page may be left by then.
  const drop = useAction({ ...sent, failureTitle: 'Hypothesis not dropped' })
  // Off the page at once, dropped once the Undo's time is over: nothing is sent before.
  const removal = useSessionRemoval<QueueItem>({
    title: (item) => `Hypothesis dropped: ${item.title}`,
    onRemove: (item) => drop.mutateAsync({ item, state: 'dropped' }),
  })
  const { waiting, others } = useMemo(() => splitQueue(queue.data?.items ?? NONE), [queue.data])
  const ordered = useMemo(() => inGivenOrder(waiting, given), [waiting, given])
  const shown = removal.kept(ordered)
  const yours = shown.filter(isYours)
  const left = shown.filter((item) => !isYours(item))
  const dropButton = (item: QueueItem) => (
    <Hint content="Drop it">
      <Button variant="ghost" size="icon" aria-label={`Drop ${item.title}`} onClick={() => removal.remove(item)}>
        <Trash2 className="size-4" />
      </Button>
    </Hint>
  )

  const columns = useMemo<ColumnDef<QueueItem>[]>(() => [
    {
      id: 'title',
      header: 'Hypothesis',
      accessorFn: (row) => `${row.title} ${row.hypothesis} ${row.family}`,
      sortable: true,
      cell: ({ row }) => (
        <div className="min-w-0 max-w-[30rem] whitespace-normal">
          <span className="font-medium">{row.title}</span>
          <p className="line-clamp-2 text-xs text-muted-foreground">{row.hypothesis}</p>
        </div>
      ),
    },
    {
      id: 'state',
      header: 'State',
      accessorFn: (row) => QUEUE_STATE[row.state].label,
      sortable: true,
      filterable: true,
      cell: ({ row }) => <Badge tone={QUEUE_STATE[row.state].tone}>{QUEUE_STATE[row.state].label}</Badge>,
    },
    {
      id: 'outcome',
      header: 'What became of it',
      accessorFn: (row) => row.conclusion ?? '',
      cell: ({ row }) => (
        <div className="min-w-0 max-w-[26rem] whitespace-normal text-xs">
          {row.conversation && (
            <Link className="underline underline-offset-2" to={`/agent/${encodeURIComponent(row.conversation)}`}>
              Its task
            </Link>
          )}
          {row.experiment && <> · experiment <Link className="font-mono underline underline-offset-2" to="/backtests/experiments">{row.experiment}</Link></>}
          {row.conclusion && <p className="mt-0.5 text-muted-foreground">{row.conclusion}</p>}
        </div>
      ),
    },
    {
      id: 'actions',
      header: 'Actions',
      align: 'right',
      cell: ({ row }) =>
        row.state === 'taken' ? null : (
          <Hint content="Put it back: it waits again, last of yours">
            <Button variant="ghost" size="icon" aria-label={`Put ${row.title} back in the queue`}
              onClick={() => change.mutate({ item: row, state: 'waiting' })}>
              <RotateCcw className="size-4" />
            </Button>
          </Hint>
        ),
    },
  // eslint-disable-next-line react-hooks/exhaustive-deps
  ], [revision])

  return (
    <>
      <PageHeader
        title="Research queue"
        description="Hypotheses waiting to be tried, in the order the research autopilot takes them: yours first, then those research tasks left."
        actions={
          <Button size="sm" leftIcon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
            New hypothesis
          </Button>
        }
      />
      <QueryState query={queue}>
        {(data) => (
          <div className="space-y-4">
            {state.data && !state.data.enabled ? (
              <Alert tone="neutral">
                <AlertDescription>
                  The AI agent is off: hypotheses are kept here, and tried once it is on with its research autopilot.
                </AlertDescription>
              </Alert>
            ) : !data.autopilot ? (
              <Alert tone="neutral">
                <AlertDescription>
                  <span>No research autopilot yet: make it from a template on Routines. Each trading day once the market is closed, it takes the next hypothesis here.</span>{' '}
                  <ButtonLink href="/agent/routines" size="sm" variant="outline" className="ml-1">Routines</ButtonLink>
                </AlertDescription>
              </Alert>
            ) : !data.autopilot.enabled ? (
              <Alert tone="neutral">
                <AlertDescription>{data.autopilot.name} is switched off: nothing here is tried until it is on again (Routines).</AlertDescription>
              </Alert>
            ) : null}
            {data.tired.length > 0 && (
              <p className="text-sm text-text-secondary">
                Tried long with nothing that held on later days, these families wait behind the others: {data.tired.join(', ')}.
              </p>
            )}
            {change.error && (
              <Alert tone="danger" role="alert">
                <AlertDescription>{errorText(change.error, describe)}</AlertDescription>
              </Alert>
            )}
            <Panel
              bar
              title="Waiting"
              description={`Research tasks keep ${data.limits.agent_waiting} of theirs waiting at most, ${data.limits.per_conversation} from one task.`}
            >
              <Views value={shown.length === 0 ? 'none' : 'waiting'}>
                {shown.length === 0 ? (
                  <p className="text-sm text-muted-foreground">
                    Nothing waits. The autopilot then reads the forward checks and the newest autopsies, and files what deserves an experiment.
                  </p>
                ) : (
                  <div role="group" aria-label="Waiting, in the order they are tried">
                    <SortableList
                      label="Yours, in the order they are tried"
                      value={yours}
                      onChange={(now) => {
                        const moved = moveOf(ordered.filter(isYours), now)
                        if (!moved) return
                        setGiven(moved.order)
                        change.mutate(moved)
                      }}
                      getKey={(item) => item.id}
                      getName={(item) => item.title}
                      disabled={yours.length === 1}
                      // Lines of one list with those under them: a card only while it is held.
                      className="gap-0"
                      itemClassName="items-start rounded-none border-0 border-b bg-transparent py-3 pl-0 pr-0 text-base last:border-b-0 data-held:rounded-lg data-held:bg-surface-raised"
                    >
                      {(item, index) => (
                        <Waiting item={item} place={index + 1} timezone={timezone}>{dropButton(item)}</Waiting>
                      )}
                    </SortableList>
                    <ItemList as="ol" aria-label="Those research tasks left, in the order they are tried" removal={removal}
                      className={cn('flex flex-col divide-y divide-border', yours.length > 0 && left.length > 0 && 'border-t border-border')}>
                      {left.map((item, index) => (
                        // Their places under those of the operator's, which stand beside a grip.
                        <li key={item.id} className={cn('py-3 transition-[padding] duration-300 ease-soft motion-reduce:transition-none', yours.length > 0 && 'pl-9')}>
                          <Waiting item={item} place={yours.length + index + 1} timezone={timezone}>
                            <Hint content="Take it as yours: tried before every task's, last of yours">
                              <Button variant="ghost" size="icon" aria-label={`Take ${item.title} as yours`}
                                onClick={() => change.mutate({ item, move: asYours(waiting) })}>
                                <UserCheck className="size-4" />
                              </Button>
                            </Hint>
                            {dropButton(item)}
                          </Waiting>
                        </li>
                      ))}
                    </ItemList>
                  </div>
                )}
              </Views>
            </Panel>
            <AdvancedDataTable<QueueItem>
              title="Tried, being tried, dropped"
              searchPlaceholder="Search a hypothesis…"
              emptyTitle="Nothing tried yet"
              emptyDescription="Each hypothesis the autopilot takes is listed here with its task, the experiment it became and what it concluded."
              data={others}
              columns={columns}
              getRowId={(row) => row.id}
              defaultPageSize={10}
              selectable={false}
            />
          </div>
        )}
      </QueryState>
      {adding && <NewHypothesisDialog onClose={() => setAdding(false)} />}
    </>
  )
}
