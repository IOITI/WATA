// Operations › Cluster: the servers WATA runs on, which one leads, whether another would take over, and what may be
// asked of them. A server that waits shows it alone while none that leads can be reached (StandbyPage.tsx).

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  CheckList,
  Columns,
  DescriptionList,
  EmptyText,
  formatDateTime,
  Freshness,
  Hint,
  InteractiveTimeline,
  PageHeader,
  Panel,
  QueryState,
  RelativeTime,
  Section,
  StatusBadge,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TopologyMap,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { Plus, Repeat } from 'lucide-react'
import { useState } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import { typedPercent } from '@/lib/percent'
import { withFullStop } from '@/lib/sentence'
import type { ClusterView } from '@/lib/types'

import { ClusterConfirm, InviteDialog } from './ClusterDialogs'
import type { Asked } from './ClusterDialogs'
import { changeSaid, CHECK_LABEL, clusterMap, keyInGroups, machineOf, partLabel, partOf, partStatus, releaseOf, sentence, VOTE_ID } from './clusterModel'
import { BeginningAlert, SetUpPanel } from './SetUpPanel'
import { CLUSTER_EVERY, useCluster, useKnownView } from './useCluster'

/** Why nothing may be asked here, null when it may. */
const unavailableOf = (view: ClusterView | undefined): string | null =>
  view && !view.actions_enabled ? 'Operator actions are disabled in the configuration' : null

function ServerPanel({ view, name, unavailable, onRemove }: { view: ClusterView; name: string; unavailable: string | null; onRemove: () => void }) {
  const { timezone } = useSession()
  const state = view.state!
  const member = state.members.find((one) => one.name === name)!
  const machine = machineOf(state, name)
  const part = partOf(view, member)
  const reached = state.reached?.[name]
  return (
    <Panel
      title={name}
      description={name === state.server ? 'The server this page comes from.' : undefined}
      action={
        name !== state.leader &&
        state.leads && (
          <Hint content={unavailable} wrap>
            <Button size="sm" variant="outline" disabled={unavailable !== null} onClick={onRemove}>
              Remove it
            </Button>
          </Hint>
        )
      }
    >
      <div className="space-y-4">
        <DescriptionList
          layout="grid"
          columns={3}
          items={[
            { term: 'Now', details: <StatusBadge status={partStatus(part)} label={partLabel(part)} /> },
            { term: 'Release', details: releaseOf(state, name) ?? '—' },
            { term: 'Address', details: member.address },
            { term: 'Disk free', details: machine ? typedPercent(machine.disk_free_percent) : '—' },
            { term: 'Memory free', details: machine?.memory_free_percent ? typedPercent(machine.memory_free_percent) : '—' },
            {
              term: 'Last answer',
              details: name === state.server ? 'This server' : reached?.at ? <RelativeTime value={reached.at} timeZone={timezone} past /> : 'Never',
            },
          ]}
        />
        {reached?.error && <p className="text-sm text-warning">{reached.error}</p>}
        <Hint content={keyInGroups(member.key)}>
          <p className="font-mono text-xs text-muted-foreground">Key {keyInGroups(member.key.slice(0, 16))}…</p>
        </Hint>
        {machine && machine.containers.length > 0 && (
          <Section title="Containers">
            <Table density="compact" className="min-w-[28rem]" maxHeight="20rem">
              <TableHead>
                <TableRow>
                  <TableHeaderCell>Container</TableHeaderCell>
                  <TableHeaderCell>State</TableHeaderCell>
                  <TableHeaderCell>Release</TableHeaderCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {machine.containers.map((one) => (
                  <TableRow key={one.name}>
                    <TableCell className="font-medium">{one.name}</TableCell>
                    <TableCell className={one.state === 'running' ? 'text-muted-foreground' : 'text-warning'}>{one.since || one.state}</TableCell>
                    <TableCell className="tabular-nums">{one.release || '—'}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Section>
        )}
      </div>
    </Panel>
  )
}

function ChecksPanel({ view }: { view: ClusterView }) {
  const servers = view.judged!.servers
  return (
    <>
      {servers.map((server) => (
        <Panel key={server.name} title={`Can ${server.name} take over?`} description={server.able ? 'Yes, by itself.' : 'Not by itself.'}>
          <CheckList
            className="sm:grid-cols-2"
            label={`What a takeover by ${server.name} needs`}
            checks={server.checks.map((check) => ({ id: check.name, label: CHECK_LABEL[check.name], state: check.state, detail: check.detail }))}
          />
        </Panel>
      ))}
    </>
  )
}

function HistoryPanel({ view }: { view: ClusterView }) {
  const { timezone } = useSession()
  const changes = [...(view.state!.history ?? [])].reverse()
  return (
    <Panel title="Changes of leader" description="Each change of the server that leads. Telegram says it too.">
      {changes.length === 0 ? (
        <EmptyText>Nothing yet.</EmptyText>
      ) : (
        <InteractiveTimeline
          label="Changes of the lead"
          collapsible={false}
          items={changes.map((change) => ({
            id: String(change.term),
            title: changeSaid(change),
            timestamp: formatDateTime(change.at, timezone),
            status: change.how === 'took' || change.how === 'forced' ? 'warning' : 'completed',
            statusLabel: `Term ${change.term}`,
          }))}
        />
      )}
    </Panel>
  )
}

/** The server that asks to come in. */
function ComingAlert({ view, unavailable, onAsk }: { view: ClusterView; unavailable: string | null; onAsk: (asked: Asked) => void }) {
  const away = useAction({ mutationFn: api.turnServerAway, invalidates: [['cluster']] })
  const coming = view.state!.coming
  if (!coming) return null
  return (
    <Alert tone="info">
      <AlertTitle>{coming.name} asks to come in</AlertTitle>
      <AlertDescription>
        <p>
          From {coming.seen_from}
          {coming.vote_only ? ', to vote only' : ', to hold a copy of everything'}. Its key: <span className="font-mono text-xs break-words">{keyInGroups(coming.key)}</span>
        </p>
        <div className="mt-3 flex flex-wrap gap-2">
          <Button size="sm" disabled={unavailable !== null} onClick={() => onAsk({ what: 'let-in', coming })}>
            Let it in
          </Button>
          <Button size="sm" variant="outline" disabled={unavailable !== null} pending={away.isPending} onClick={() => away.mutate()}>
            Turn it away
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  )
}

/** The cluster, whole: on the page of the server that leads, and on a server that waits while there is none. */
export function ClusterOverview({ view, onAsk, troubleSaid = false }: { view: ClusterView; onAsk: (asked: Asked) => void; troubleSaid?: boolean }) {
  const state = view.state!
  const judged = view.judged!
  const unavailable = unavailableOf(view)
  const [chosen, setChosen] = useState<string | null>(null)
  const { nodes, links } = clusterMap(view)
  const shown = chosen && state.members.some((member) => member.name === chosen) ? chosen : null
  const others = state.members.some((member) => member.name !== state.leader && !member.vote_only)
  return (
    <>
      <ComingAlert view={view} unavailable={unavailable} onAsk={onAsk} />
      <Panel bar title={judged.title} description={judged.then || undefined}>
        <div className="space-y-4">
          {judged.trouble && !troubleSaid && (
            <Alert tone={judged.grave ? 'danger' : 'warning'}>
              <AlertDescription>{sentence(judged.trouble)}</AlertDescription>
            </Alert>
          )}
          <TopologyMap label="The servers and what links them" nodes={nodes} links={links} value={shown} onChange={(id) => id !== VOTE_ID && setChosen(id === shown ? null : id)} />
          {others && state.leads && (
            <label className="flex flex-wrap items-center gap-3 text-sm">
              <Switch checked={!state.hold} disabled={unavailable !== null} onChange={() => onAsk({ what: 'takeover', on: Boolean(state.hold) })} />
              Automatic takeover
              <span className="text-muted-foreground">{state.hold ? 'Off: nothing trades until you have another server lead.' : 'On: the ready server takes the lead by itself.'}</span>
            </label>
          )}
        </div>
      </Panel>
      {shown && <ServerPanel view={view} name={shown} unavailable={unavailable} onRemove={() => onAsk({ what: 'remove', name: shown })} />}
      <Columns>
        <div className="flex min-w-0 flex-col gap-6">
          <ChecksPanel view={view} />
          {judged.servers.length === 0 && (
            <Panel title="Can another server take over?">
              <EmptyText>No other server holds a copy yet. Add one.</EmptyText>
            </Panel>
          )}
        </div>
        <HistoryPanel view={view} />
      </Columns>
    </>
  )
}

export function ClusterPage() {
  const query = useCluster()
  const view = query.data
  const [asked, setAsked] = useState<Asked | null>(null)
  const [inviting, setInviting] = useState(false)
  const known = useKnownView(view)
  const state = view?.state
  const unavailable = unavailableOf(view)
  const inCluster = Boolean(state && !state.alone)
  const ready = state?.ready
  return (
    <>
      <PageHeader
        title="Cluster"
        description="The servers WATA runs on: one trades, the others hold a copy of everything and wait."
        actions={
          <>
            <Freshness query={query} every={CLUSTER_EVERY} />
            {inCluster && state!.leads && (
              <>
                <Hint content={unavailable ?? (ready ? undefined : 'No other server is ready to lead')} wrap>
                  <Button variant="outline" size="sm" leftIcon={<Repeat className="size-3.5" aria-hidden />} disabled={unavailable !== null || !ready} onClick={() => setAsked({ what: 'lead', to: ready! })}>
                    {ready ? `Have ${ready} lead` : 'Move the lead'}
                  </Button>
                </Hint>
                <Hint content={unavailable} wrap>
                  <Button size="sm" leftIcon={<Plus className="size-3.5" aria-hidden />} disabled={unavailable !== null} onClick={() => setInviting(true)}>
                    Add a server
                  </Button>
                </Hint>
              </>
            )}
          </>
        }
      />
      <QueryState query={query} every={CLUSTER_EVERY}>
        {(view) => {
          if (!view.available || !view.state) {
            return (
              <Alert tone="neutral">
                <AlertTitle>The agent of this server does not answer</AlertTitle>
                <AlertDescription>
                  {withFullStop(view.error ?? '')} It comes with release 1.3.0, and may just be starting again. On the server, systemctl status watacluster says how it is.
                </AlertDescription>
              </Alert>
            )
          }
          return (
            <div className="flex flex-col gap-6">
              <BeginningAlert state={view.state} unavailable={unavailable} />
              {view.state.alone ? <SetUpPanel unavailable={unavailable} /> : <ClusterOverview view={view} onAsk={setAsked} />}
            </div>
          )
        }}
      </QueryState>
      {inviting && known && <InviteDialog state={known.state!} onClose={() => setInviting(false)} />}
      {asked && known && <ClusterConfirm asked={asked} state={known.state!} holds={known.holds} onClose={() => setAsked(null)} />}
    </>
  )
}
