import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Button,
  Columns,
  DependencyTrace,
  formatDateTime,
  formatNumber,
  LiveList,
  LiveListItem,
  PageHeader,
  Panel,
  QueryState,
  StatusBadge,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { ConfirmLiveAction } from '@/components/ConfirmLiveAction'
import { useLandOnceDrawn } from '@/components/useLandOnceDrawn'
import { useNarrow } from '@/components/useNarrow'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import { asPagesWrite } from '@/lib/sentence'
import type { Health, ServiceHealth } from '@/lib/types'

import { ClaudePanel } from './ClaudePanel'
import { ContainersPanel } from './ContainersPanel'
import { LicencesPanel } from './LicencesPanel'
import { ReleasePanel } from './ReleasePanel'
import { SaxoCallbackOutcome, SaxoPanel } from './SaxoPanel'
import { ServiceActions } from './ServiceActions'
import { MAP_HEIGHT, MAP_LINKS, MAP_WIDTH, serviceMap } from './serviceMap'
import { inTrouble, worstFirst } from './serviceTrouble'
import { useRelease } from './useRelease'
import { useServices } from './useServices'

// The page that says more of a service, where there is one.
const SERVICE_PAGES: Record<string, string> = { ta_engine: '/ta/monitor', disk: '/system/disk', cluster: '/system/cluster' }

function ServiceName({ service }: { service: ServiceHealth }) {
  const page = SERVICE_PAGES[service.id]
  if (!page) return service.name
  return (
    <TextLink variant="hover" href={page} data-page-name={undefined}>
      {service.name}
    </TextLink>
  )
}

/** What can be done of a service that is not well: nothing beside one that is. */
function ServiceHelp({ service, health, stacked = false }: { service: ServiceHealth; health: Health; stacked?: boolean }) {
  if (service.status === 'ok') return null
  // The moment of the check, in UTC: the services' log lines are written so.
  const incident = { kind: 'incident', id: service.id, at: health.checked_at.slice(0, 16).replace('T', ' ') } as const
  return (
    <span className="flex flex-wrap items-center gap-2">
      {inTrouble(service) && <ServiceActions service={service} />}
      {/* An icon beside buttons or in a column of its own; alone on its line, it says its words. */}
      {stacked && !inTrouble(service) ? (
        <AskAgentLink subject={incident} />
      ) : (
        <AskAgentLink compact label={`Ask the AI agent what went wrong with ${service.name}`} subject={incident} />
      )}
    </span>
  )
}

/** Each service and what its check saw, those that need a look first. On a phone, one under the other: a table would be cut. */
function Services({ health }: { health: Health }) {
  const narrow = useNarrow()
  const services = worstFirst(health.services)
  if (narrow) {
    return (
      <LiveList aria-label="Services">
        {services.map((service) => (
          <LiveListItem key={service.id} className="space-y-1.5 py-3 text-sm">
            <span className="flex items-start justify-between gap-3">
              <span className="font-medium">
                <ServiceName service={service} />
              </span>
              <StatusBadge status={service.status} />
            </span>
            <span className="block text-muted-foreground">{asPagesWrite(service.detail)}</span>
            <ServiceHelp stacked service={service} health={health} />
          </LiveListItem>
        ))}
      </LiveList>
    )
  }
  return (
    <Table density="compact" className="min-w-[32rem]">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Service</TableHeaderCell>
          <TableHeaderCell>State</TableHeaderCell>
          <TableHeaderCell>What was observed</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody live>
        {services.map((service) => (
          <TableRow key={service.id}>
            <TableCell className="font-medium">
              <ServiceName service={service} />
            </TableCell>
            <TableCell>
              <StatusBadge status={service.status} />
            </TableCell>
            <TableCell className="text-muted-foreground">
              <span className="flex flex-wrap items-center justify-between gap-2">
                <span>{asPagesWrite(service.detail)}</span>
                <ServiceHelp service={service} health={health} />
              </span>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Queues({ health }: { health: Health }) {
  if (health.queues.length === 0) {
    return <p className="py-4 text-center text-sm text-muted-foreground">RabbitMQ did not answer.</p>
  }
  return (
    <Table density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Queue</TableHeaderCell>
          <TableHeaderCell numeric>Waiting messages</TableHeaderCell>
          <TableHeaderCell numeric>Consumers</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {health.queues.map((queue) => (
          <TableRow key={queue.name}>
            <TableCell className="font-mono">{queue.name}</TableCell>
            <TableCell numeric>
              {queue.declared ? formatNumber(queue.messages) : 'not declared'}
            </TableCell>
            <TableCell numeric>{formatNumber(queue.consumers)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Watchlist({ health, timeZone }: { health: Health; timeZone: string }) {
  const snapshot = health.watchlist
  if (!snapshot) {
    return <p className="py-4 text-center text-sm text-muted-foreground">No snapshot available.</p>
  }
  const figures: [string, string][] = [
    ['Turbos cached', `${snapshot.warm_entries ?? 0} of ${snapshot.configured_targets ?? 0}`],
    ['Stale entries', formatNumber(snapshot.stale_entries ?? 0)],
    [
      'Price streams',
      `${snapshot.active_stream_subscriptions ?? 0} of ${snapshot.desired_stream_subscriptions ?? 0}`,
    ],
    ['Last refresh', formatDateTime(snapshot.last_refresh_completed_at, timeZone)],
    ['Refresh errors', formatNumber(snapshot.last_refresh_errors?.length ?? 0)],
  ]
  return (
    <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-xs sm:grid-cols-3">
      {figures.map(([label, value]) => (
        <div key={label}>
          <dt className="text-muted-foreground">{label}</dt>
          <dd className="mt-0.5 font-medium tabular-nums">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

function DailyReport() {
  const [confirming, setConfirming] = useState(false)
  const reportMutation = useAction({
    mutationFn: api.requestDailyStats,
    success: { title: 'Daily report requested', description: 'It arrives on Telegram.' },
    failure: 'inline',
    onSuccess: () => setConfirming(false),
  })

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          reportMutation.reset()
          setConfirming(true)
        }}
      >
        Send the daily report now
      </Button>
      <ConfirmLiveAction
        open={confirming}
        title="Send the daily report now"
        confirmLabel="Slide to request"
        doneLabel="Requested"
        pending={reportMutation.isPending}
        error={reportMutation.error}
        onConfirm={() => reportMutation.mutate()}
        onClose={() => setConfirming(false)}
        description={
          <>
            The position monitor sends the daily statistics to Telegram, as the scheduler asks it to at 22:00. It also
            writes today&apos;s row of the <code>trade_performance</code> table, and that row is written only once: asked
            before the last trade of the day, it keeps the figures of this moment.
          </>
        }
      />
    </>
  )
}

export function SystemPage() {
  const { timezone, version, actions_enabled: actionsEnabled } = useSession()
  const healthQuery = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: 15_000 })
  const health = healthQuery.data
  // What stands above Saxo's panel, which the top bar leads to: the panels read it through the same queries.
  const [release, services] = [useRelease(), useServices()]
  useLandOnceDrawn(!healthQuery.isPending && !release.isPending && !services.isPending)

  return (
    <>
      <PageHeader
        title="System"
        description={
          health
            ? `WATA ${version} · checked ${formatDateTime(health.checked_at, timezone)}`
            : `WATA ${version}`
        }
      />

      <SaxoCallbackOutcome />

      <QueryState query={healthQuery}>
        {(health) => (
          <Panel
            bar
            title="Services"
            description="Whether each service does its work. What Docker says of its container is under Containers."
            bodyClassName="pt-2"
          >
            {/* The services as a map, where there is room for it; the table says the same, line by line. */}
            <DependencyTrace
              className="mb-4 hidden lg:flex"
              nodes={serviceMap(health.services)}
              connections={MAP_LINKS}
              width={MAP_WIDTH}
              height={MAP_HEIGHT}
              nodeSize={30}
              label="WATA's services, and what each one calls"
            />
            <Services health={health} />
          </Panel>
        )}
      </QueryState>

      <ReleasePanel timeZone={timezone} />

      <ContainersPanel timeZone={timezone} />

      {/* The queues and the watchlist, from the health read above: its loading and its error are said there. */}
      {health && (
        <Columns density="compact">
          <Panel title="Queues" bodyClassName="pt-2">
            <Queues health={health} />
          </Panel>
          <Panel title="Watchlist manager">
            <Watchlist health={health} timeZone={timezone} />
          </Panel>
        </Columns>
      )}

      <SaxoPanel />

      <ClaudePanel />

      <Panel
        title="Daily report"
        description="The statistics the position monitor sends to Telegram at the end of the day."
      >
        {actionsEnabled ? (
          <DailyReport />
        ) : (
          <Alert tone="neutral">
            <AlertDescription>
              Operator actions are switched off in the configuration (<code>admin.actions_enabled</code>).
            </AlertDescription>
          </Alert>
        )}
      </Panel>

      <LicencesPanel />
      <AgentSheet />
    </>
  )
}
