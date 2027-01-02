import {
  Alert,
  AlertDescription,
  Badge,
  formatNumber,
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
} from 'ioiti-ui'
import { useState } from 'react'

import { useNarrow } from '@/components/useNarrow'
import { plural } from '@/lib/plural'
import type { ReleaseContainer, ServicesState, WataService } from '@/lib/types'

import { RestartButton, RestartDialog, RestartProgress } from './RestartViews'
import { reasonsSaid, versionSaid } from './release'
import { containerSaid, pendingSaid, restartUnavailable, withPendingChanges } from './restarts'
import { useRelease } from './useRelease'
import { useServices } from './useServices'

interface ContainerRow {
  service: WataService
  /** What it runs, as watadeploy says it; none before it said anything. */
  release: ReleaseContainer | undefined
}

function ContainerName({ service }: { service: WataService }) {
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1 font-medium">
      <span>{service.name}</span>
      {service.trading_path && (
        <Hint content="Trades, or decides when to: not restarted with a position open or the market open, unless asked anyway">
          <Badge variant="outline">Trading</Badge>
        </Hint>
      )}
    </span>
  )
}

/** What its container does, and what went wrong with it last. */
function ContainerState({ service, timeZone }: { service: WataService; timeZone: string }) {
  return (
    <>
      {containerSaid(service, timeZone)}
      {service.oom_killed && <span className="ml-1 text-negative">· stopped for lack of memory</span>}
      {service.last_restart && !service.last_restart.ok && (
        <span className="ml-1 text-negative">· its last restart failed: {service.last_restart.detail}</span>
      )}
    </>
  )
}

function ContainerRelease({ release, newest }: { release: ReleaseContainer | undefined; newest: string | undefined }) {
  const waits = release?.kind === 'change' || release?.kind === 'optional'
  if (!waits || !release) return <span className="text-muted-foreground">{versionSaid(release, newest)}</span>
  return (
    <Hint content={`What ${newest} changes for it: ${reasonsSaid(release)}. The Release panel above applies it.`}>
      <span className="text-warning">{versionSaid(release, newest)}</span>
    </Hint>
  )
}

/** The changes saved since it started, which it does not run with. */
function ContainerChanges({ service }: { service: WataService }) {
  const pending = pendingSaid(service)
  if (!pending) return <span className="text-muted-foreground">Up to date</span>
  return (
    <Hint content={service.pending.paths.length ? service.pending.paths.join(', ') : undefined}>
      <span className="text-warning">{pending}</span>
    </Hint>
  )
}

/** The containers, a line each; on a phone one under the other, its restart with it: a table's last column is off the screen. */
function Containers({
  state,
  timeZone,
  onRestart,
  releases,
  newest,
}: {
  state: ServicesState
  timeZone: string
  onRestart: (ids: string[]) => void
  /** What each container runs, by its name, as watadeploy says it; empty before it said anything. */
  releases: Record<string, ReleaseContainer>
  newest: string | undefined
}) {
  const narrow = useNarrow()
  const rows: ContainerRow[] = state.services.map((service) => ({
    service,
    release: service.container ? releases[service.container] : undefined,
  }))
  const restart = (service: WataService) => (
    <RestartButton label="Restart" unavailable={restartUnavailable(state, service)} onClick={() => onRestart([service.id])} />
  )
  if (narrow) {
    return (
      <LiveList aria-label="Containers">
        {rows.map(({ service, release }) => (
          <LiveListItem key={service.id} className="space-y-1.5 py-3 text-sm">
            <span className="flex items-start justify-between gap-3">
              <ContainerName service={service} />
              <span className="shrink-0 tabular-nums">
                <ContainerRelease release={release} newest={newest} />
              </span>
            </span>
            <span className="flex items-center justify-between gap-3">
              <span className="min-w-0 text-muted-foreground">
                <ContainerState service={service} timeZone={timeZone} />
                {!!service.restart_count && ` · ${plural(service.restart_count, 'restart')}`}
                {pendingSaid(service) && (
                  <span className="block">
                    <ContainerChanges service={service} />
                  </span>
                )}
              </span>
              <span className="shrink-0">{restart(service)}</span>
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
          <TableHeaderCell>Service</TableHeaderCell>
          <TableHeaderCell>Container</TableHeaderCell>
          <TableHeaderCell>Release</TableHeaderCell>
          <TableHeaderCell numeric>Restarts</TableHeaderCell>
          <TableHeaderCell>Configuration</TableHeaderCell>
          <TableHeaderCell>
            <span className="sr-only">Restart</span>
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map(({ service, release }) => (
          <TableRow key={service.id}>
            <TableCell>
              <ContainerName service={service} />
            </TableCell>
            <TableCell className="text-muted-foreground">
              <ContainerState service={service} timeZone={timeZone} />
            </TableCell>
            <TableCell className="tabular-nums">
              <ContainerRelease release={release} newest={newest} />
            </TableCell>
            <TableCell numeric>{service.restart_count === null ? '—' : formatNumber(service.restart_count)}</TableCell>
            <TableCell>
              <ContainerChanges service={service} />
            </TableCell>
            <TableCell className="py-1.5 text-right">{restart(service)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/**
 * WATA's containers as Docker has them, through the control service: since
 * when each runs, the saved changes it does not run with, and its restart.
 */
export function ContainersPanel({ timeZone }: { timeZone: string }) {
  const servicesQuery = useServices()
  const state = servicesQuery.data
  const release = useRelease().data
  const releases = Object.fromEntries((release?.status.containers ?? []).map((entry) => [entry.container, entry]))
  const [asked, setAsked] = useState<string[] | null>(null)
  const pending = state ? withPendingChanges(state) : []

  return (
    <Panel
      id="containers"
      title="Containers"
      description="What Docker says of each of WATA's containers, through the control service, the release each runs, and the saved changes each does not run with yet: a service reads the configuration when it starts, and a restart keeps the release it runs."
      action={
        state &&
        pending.length > 0 && (
          <RestartButton
            variant="primary"
            label={`Restart the ${pending.length === 1 ? 'one' : pending.length} with changes`}
            unavailable={restartUnavailable(state)}
            onClick={() => setAsked(pending.map((service) => service.id))}
          />
        )
      }
      // A column's gap, not a margin: it reaches QueryState's parts.
      bodyClassName="flex flex-col gap-4 pt-2"
    >
      <QueryState query={servicesQuery}>
        {(state) => (
          <>
            {!state.available && (
              <Alert tone="neutral">
                <AlertDescription>
                  {state.error}.{' '}
                  {state.starts_known
                    ? ''
                    : 'The changes not applied are counted from the admin’s own start, as if every service had started with it.'}
                </AlertDescription>
              </Alert>
            )}
            {state.plan && <RestartProgress plan={state.plan} services={state.services} />}
            <Containers
              state={state}
              timeZone={timeZone}
              onRestart={setAsked}
              releases={releases}
              newest={release?.status.newest}
            />
            <RestartDialog state={state} ids={asked} onClose={() => setAsked(null)} />
          </>
        )}
      </QueryState>
    </Panel>
  )
}
