import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  Checkbox,
  Fold,
  formatDateTime,
  Hint,
  LiveList,
  LiveListItem,
  Panel,
  QueryState,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  Views,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { Rocket } from 'lucide-react'
import { useEffect, useState } from 'react'

import { ConfirmLiveAction } from '@/components/ConfirmLiveAction'
import { useNarrow } from '@/components/useNarrow'
import { api } from '@/lib/api'
import type { ReleaseApply, ReleaseContainer, ReleaseState } from '@/lib/types'

import {
  RECORDING_ROLES,
  RELEASE_STEP_LABEL,
  RELEASE_STEP_TONE,
  applyOutcome,
  applySaid,
  applySucceeded,
  applyUnavailable,
  changedFiles,
  heldSaid,
  isCareful,
  reasonsSaid,
  refusalCure,
  refusingImages,
  releaseSaid,
  requestFollowed,
  stepMove,
  waitingContainers,
} from './release'
import { useRelease } from './useRelease'

/** An apply, container by container, as it goes and once it is done. */
export function ApplyProgress({ apply, running, timeZone }: { apply: ReleaseApply; running: boolean; timeZone: string }) {
  return (
    <Alert tone={running ? 'info' : applySucceeded(apply) ? 'success' : 'warning'} aria-live="polite">
      <AlertTitle>
        {applySaid(apply, running)} · by {apply.by}
        {apply.force ? ', anyway' : ''} · {formatDateTime(apply.finished_at ?? apply.started_at, timeZone)}
      </AlertTitle>
      <AlertDescription>
        <ol className="mt-1 space-y-1.5">
          {apply.steps.map((step) => (
            <li key={step.container} className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="font-medium text-foreground">{step.container}</span>
              <Badge
                tone={RELEASE_STEP_TONE[step.state]}
                dot={step.state === 'recreating' || step.state === 'starting'}
                done={step.state === 'ready'}
              >
                {RELEASE_STEP_LABEL[step.state]}
              </Badge>
              <span className="text-xs text-muted-foreground">
                {stepMove(step)}
                {step.detail && step.state !== 'ready' ? ` · ${step.detail}` : ''}
              </span>
            </li>
          ))}
        </ol>
        <Fold open={!running}>
          <p className="pt-2 text-xs">{applyOutcome(apply)}</p>
        </Fold>
      </AlertDescription>
    </Alert>
  )
}

/**
 * The confirmation of an apply: what holds each container back now, which only "Apply anyway" goes past
 * (recorded in the audit trail), then what changes for each. The server reads the guards again before each
 * container, whatever is said here.
 */
function ApplyDialog({
  state,
  ids,
  onClose,
  onAsked,
}: {
  state: ReleaseState
  ids: string[] | null
  onClose: () => void
  onAsked: (requestId: string) => void
}) {
  const [anyway, setAnyway] = useState(false)
  const entries = waitingContainers(state).filter((entry) => ids?.includes(entry.container))
  const held = entries.filter((entry) => state.held[entry.container])
  const careful = entries.some(isCareful)
  const newest = state.status.newest
  const mutation = useAction({
    mutationFn: () => api.applyRelease(entries.map((entry) => entry.container), held.length > 0 && anyway),
    invalidates: [['release']],
    failure: 'inline',
    onSuccess: ({ request }) => {
      onAsked(request.id)
      close()
    },
  })
  const close = () => {
    setAnyway(false)
    mutation.reset()
    onClose()
  }
  return (
    <ConfirmLiveAction
      open={ids !== null && entries.length > 0}
      title={entries.length === 1 ? `Apply ${newest} to ${entries[0].container}` : `Apply ${newest} to ${entries.length} containers`}
      gesture={careful ? 'slide' : 'button'}
      confirmLabel={careful ? 'Slide to apply' : 'Apply'}
      doneLabel="Asked"
      pending={mutation.isPending}
      blocked={held.length > 0 && !anyway}
      error={mutation.error}
      warning={
        careful
          ? 'A container that trades or records stops for seconds to a minute while it is recreated: no signal is taken, no exit decided, no bar recorded by it meanwhile.'
          : 'Each container stops for a few seconds while it is recreated on the new image.'
      }
      description={
        <div className="space-y-3">
          {held.length > 0 && (
            <div className="space-y-2">
              <Alert tone="danger">
                <AlertTitle>Held back now</AlertTitle>
                <AlertDescription>
                  <ul className="list-disc pl-5">
                    {held.map((entry) => (
                      <li key={entry.container}>
                        {entry.container}: {state.held[entry.container]}
                      </li>
                    ))}
                  </ul>
                </AlertDescription>
              </Alert>
              <p className="text-xs text-muted-foreground">
                The server checks the same again before each container and refuses unless you apply anyway. The audit
                trail and the deploy&apos;s history then record what held it back.
              </p>
              <Checkbox label="Apply anyway" checked={anyway} onChange={(event) => setAnyway(event.target.checked)} />
            </div>
          )}
          <p>
            The server recreates them one after the other on {newest}&apos;s image, each once the one before is at work
            again; one that does not stay up is put back on its image of before, and the rest waits.
          </p>
          <ul className="space-y-2">
            {entries.map((entry) => (
              <li key={entry.container} className="rounded-lg border border-border/60 px-3 py-2">
                <p className="font-medium text-foreground">
                  {entry.container} <span className="font-normal text-muted-foreground">· {entry.version} → {newest}</span>
                </p>
                <p className="text-xs">Changes {reasonsSaid(entry)}.</p>
              </li>
            ))}
          </ul>
          {entries.some((entry) => entry.container === 'admin1') && (
            <p className="text-xs text-muted-foreground">
              The admin goes last: this page loses its session, sign in again in a few seconds.
            </p>
          )}
        </div>
      }
      onConfirm={() => mutation.mutate()}
      onClose={close}
    />
  )
}

function WaitingName({ entry }: { entry: ReleaseContainer }) {
  const records = RECORDING_ROLES.has(entry.role)
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1 font-medium">
      <span>{entry.container}</span>
      {isCareful(entry) && (
        <Hint
          content={
            records
              ? 'Records what cannot be fetched again: a deploy waits for the market to close, unless asked anyway'
              : 'Trades, or decides when to: a deploy waits for the market to close and no position open, unless asked anyway'
          }
        >
          <Badge variant="outline">{records ? 'Records' : 'Trading'}</Badge>
        </Hint>
      )}
    </span>
  )
}

/** What the newest release changes for a container, its files in a hint. */
function WaitingChanges({ entry }: { entry: ReleaseContainer }) {
  return (
    <Hint content={changedFiles(entry) ?? undefined}>
      <span>{reasonsSaid(entry)}</span>
    </Hint>
  )
}

function WaitingNow({ state, entry }: { state: ReleaseState; entry: ReleaseContainer }) {
  const held = heldSaid(state, entry)
  return held ? <span className="text-warning">{held}</span> : <span className="text-positive">May go now</span>
}

/** Applies the release to a container, and to those that change because of the same files. */
function ApplyButton({ state, entry, onApply, unavailable }: {
  state: ReleaseState
  entry: ReleaseContainer
  onApply: (ids: string[]) => void
  unavailable: string | null
}) {
  const group = entry.group
    ? waitingContainers(state)
        .filter((other) => other.group === entry.group)
        .map((other) => other.container)
    : [entry.container]
  return (
    <Hint
      content={
        unavailable ??
        (group.length > 1
          ? `With ${group.filter((name) => name !== entry.container).join(', ')}: they change because of the same files, and move together`
          : undefined)
      }
      wrap
    >
      <Button variant="outline" size="sm" disabled={unavailable !== null} onClick={() => onApply(group)}>
        Apply
      </Button>
    </Hint>
  )
}

/** The containers that wait for the newest release, a line each; on a phone one under the other, its button with it. */
function Waiting({
  state,
  onApply,
  unavailable,
}: {
  state: ReleaseState
  onApply: (ids: string[]) => void
  unavailable: string | null
}) {
  const narrow = useNarrow()
  const newest = state.status.newest
  const waiting = waitingContainers(state)
  if (narrow) {
    return (
      <LiveList aria-label="Containers that wait">
        {waiting.map((entry) => (
          <LiveListItem key={entry.container} className="space-y-1.5 py-3 text-sm">
            <span className="flex items-start justify-between gap-3">
              <WaitingName entry={entry} />
              <span className="shrink-0 tabular-nums text-muted-foreground">
                {entry.version ?? '—'} → {newest}
              </span>
            </span>
            <span className="block text-muted-foreground">
              <WaitingChanges entry={entry} />
            </span>
            <span className="flex items-center justify-between gap-3">
              <span className="min-w-0">
                <WaitingNow state={state} entry={entry} />
              </span>
              <span className="shrink-0">
                <ApplyButton state={state} entry={entry} onApply={onApply} unavailable={unavailable} />
              </span>
            </span>
          </LiveListItem>
        ))}
      </LiveList>
    )
  }
  return (
    // Positioned: the last column's name, for screen readers alone, stays in the frame that scrolls it.
    <Table density="compact" className="min-w-[40rem]">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Container</TableHeaderCell>
          <TableHeaderCell>Runs</TableHeaderCell>
          <TableHeaderCell>What {newest} changes for it</TableHeaderCell>
          <TableHeaderCell>Now</TableHeaderCell>
          <TableHeaderCell>
            <span className="sr-only">Apply</span>
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody live>
        {waiting.map((entry) => (
          <TableRow key={entry.container}>
            <TableCell>
              <WaitingName entry={entry} />
            </TableCell>
            <TableCell className="tabular-nums">{entry.version ?? '—'}</TableCell>
            <TableCell className="text-muted-foreground">
              <WaitingChanges entry={entry} />
            </TableCell>
            <TableCell>
              <WaitingNow state={state} entry={entry} />
            </TableCell>
            <TableCell className="py-1.5 text-right">
              <ApplyButton state={state} entry={entry} onApply={onApply} unavailable={unavailable} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/**
 * The newest release installed on the server, what each container runs, and what waits for it: a deploy
 * recreates only the containers it changes, each when nothing holds it back, and the rest waits for an apply
 * from here or from the server (watadeploy apply).
 */
export function ReleasePanel({ timeZone }: { timeZone: string }) {
  const releaseQuery = useRelease()
  const state = releaseQuery.data
  const [asked, setAsked] = useState<string[] | null>(null)
  const [request, setRequest] = useState<{ id: string; at: number } | null>(null)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!request) return
    const timer = window.setInterval(() => setNow(Date.now()), 5_000)
    return () => window.clearInterval(timer)
  }, [request])
  const waiting = state ? waitingContainers(state) : []
  const unavailable = state ? applyUnavailable(state) : null
  const followed = requestFollowed(state, request?.id ?? null, request?.at ?? null, now)
  // The apply that runs, else the last one, whoever asked: the same panel, which goes from its steps to what it came to.
  const apply = state?.applying ?? state?.status.last ?? null

  return (
    <Panel
      id="release"
      title="Release"
      description="What waits for the newest release installed: a deploy recreates only the containers whose code, libraries or compose definition it changes, each once nothing holds it back. Containers, below, says what each one runs."
      action={
        state &&
        waiting.length > 0 && (
          <Hint content={unavailable} wrap>
            <Button
              variant="primary"
              size="sm"
              leftIcon={<Rocket className="size-3.5" aria-hidden />}
              disabled={unavailable !== null}
              onClick={() => setAsked(waiting.map((entry) => entry.container))}
            >
              {waiting.length === 1 ? `Apply ${state.status.newest} to the one waiting` : `Apply ${state.status.newest} to the ${waiting.length} waiting`}
            </Button>
          </Hint>
        )
      }
      // A column's gap, not a margin: it reaches QueryState's parts.
      bodyClassName="flex flex-col gap-4 pt-2"
    >
      <QueryState query={releaseQuery}>
        {(state) => !state.available ? (
          <Alert tone="neutral">
            <AlertDescription>{state.error}</AlertDescription>
          </Alert>
        ) : (
          <>
            <p className="text-sm">
              {releaseSaid(state)}
              {state.status.planned_at && (
                <span className="text-muted-foreground"> Said by the server {formatDateTime(state.status.planned_at, timeZone)}.</span>
              )}
            </p>
            {refusingImages(state).map((image) => (
              <Alert key={image.image} tone="danger">
                <AlertTitle>{image.containers.join(', ') || image.image} would not start on config.json as it is</AlertTitle>
                <AlertDescription>
                  {image.image}: {image.detail}. {refusalCure(image, state.status.newest)}
                </AlertDescription>
              </Alert>
            ))}
            {(followed?.state === 'refused' || followed?.state === 'lost') && (
              <Alert tone="warning">
                <AlertDescription>Not applied: {followed.detail}</AlertDescription>
              </Alert>
            )}
            {request && !followed && (
              <Alert tone="info">
                <AlertDescription>Asked: the server takes the request within seconds.</AlertDescription>
              </Alert>
            )}
            {apply && <ApplyProgress apply={apply} running={state.applying !== null} timeZone={timeZone} />}
            <Views value={waiting.length > 0 ? 'waiting' : 'none'}>
              {waiting.length > 0 ? (
                <Waiting state={state} onApply={setAsked} unavailable={unavailable} />
              ) : (
                <p className="text-xs text-muted-foreground">Every container runs the code of {state.status.newest}.</p>
              )}
            </Views>
            <ApplyDialog
              state={state}
              ids={asked}
              onClose={() => setAsked(null)}
              onAsked={(id) => setRequest({ id, at: Date.now() })}
            />
          </>
        )}
      </QueryState>
    </Panel>
  )
}
