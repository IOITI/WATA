import type { TopologyLink, TopologyNode } from 'ioiti-ui'
import { formatBytes } from 'ioiti-ui'

import { typedPercent } from '@/lib/percent'
import { withFullStop } from '@/lib/sentence'
import type { ClusterCheck, ClusterMachine, ClusterMember, ClusterServer, ClusterState, ClusterView, NewCluster } from '@/lib/types'

/** What the Cluster page says of the agent's state (internal/cluster/state.go). What it comes to, the server says (`judged`). */

/** The place where a cluster votes in a bucket, on the map. */
export const VOTE_ID = ':vote'

const SILENT_MS = 20_000

export type ServerPart = 'leads' | 'idle' | 'ready' | 'waits' | 'votes' | 'silent' | 'left'

const PART: Record<ServerPart, { label: string; status: TopologyNode['status'] }> = {
  leads: { label: 'Leads', status: 'ok' },
  idle: { label: 'Not trading', status: 'down' },
  ready: { label: 'Ready', status: 'ok' },
  waits: { label: 'Not ready', status: 'warning' },
  votes: { label: 'Votes', status: 'ok' },
  silent: { label: 'Silent', status: 'down' },
  left: { label: 'Left behind', status: 'down' },
}

const judgedOf = (view: ClusterView, name: string): ClusterServer | undefined => view.judged?.servers.find((one) => one.name === name)

function isSilent(state: ClusterState, name: string): boolean {
  if (name === state.server) return false
  const at = state.reached?.[name]?.at
  return !at || Date.parse(state.at) - Date.parse(at) > SILENT_MS
}

/** Whether the server that leads by what was voted really does: its programs may act. */
function leaderActs(state: ClusterState): boolean {
  if (state.leader === state.server) return state.leads
  const own = state.reached?.[state.leader ?? '']?.own
  return !own || Boolean(own.leads) // one that has said nothing of itself yet is not said to have stopped
}

/** What a server is in the cluster now. */
export function partOf(view: ClusterView, member: ClusterMember): ServerPart {
  const state = view.state!
  if (member.lost) return 'left'
  if (isSilent(state, member.name)) return 'silent'
  if (member.name === state.leader) return leaderActs(state) ? 'leads' : 'idle'
  if (member.vote_only) return 'votes'
  return judgedOf(view, member.name)?.able ? 'ready' : 'waits'
}

export const partLabel = (part: ServerPart): string => PART[part].label
export const partStatus = (part: ServerPart): TopologyNode['status'] => PART[part].status

export function machineOf(state: ClusterState, name: string): ClusterMachine | null {
  return (name === state.server ? state.machine : state.reached?.[name]?.own?.machine) ?? null
}

export function releaseOf(state: ClusterState, name: string): string | null {
  return (name === state.server ? state.release : state.reached?.[name]?.release) || null
}

function behindOf(state: ClusterState, name: string): string {
  if (state.ready === name) return 'In step'
  const lacks = state.database.behind?.[name]
  if (lacks === undefined) return 'No copy goes'
  return lacks > 0 ? `${formatBytes(lacks)} behind` : 'Nearly in step'
}

/** The cluster as a map: the servers with a copy above, what votes under them. */
export function clusterMap(view: ClusterView): { nodes: TopologyNode[]; links: TopologyLink[] } {
  const state = view.state!
  const inBucket = state.vote.by === 'bucket'
  const nodes: TopologyNode[] = state.members.map((member) => {
    const part = partOf(view, member)
    const machine = machineOf(state, member.name)
    const release = releaseOf(state, member.name)
    const figures = [release, machine && `${typedPercent(machine.disk_free_percent)} of the disk free`].filter(Boolean).join(' · ')
    return { id: member.name, name: member.name, ...labelled(part), details: figures ? [figures] : [], row: member.vote_only ? 1 : 0 }
  })
  const links: TopologyLink[] = state.members
    .filter((member) => member.name !== state.leader && !member.vote_only && state.leader)
    .map((member) => {
      const part = partOf(view, member)
      const reached = state.reached?.[member.name]
      const cut = part === 'silent' || part === 'left' || isSilent(state, state.leader!)
      const took = reached && part !== 'silent' ? ` · ${reached.milliseconds} ms` : ''
      return {
        from: state.leader!,
        to: member.name,
        directed: true,
        label: cut ? 'Cut' : `${behindOf(state, member.name)}${took}`,
        status: cut ? 'down' : state.ready === member.name ? 'ok' : 'warning',
      }
    })
  if (inBucket) {
    const lost = Boolean(state.vote.error)
    nodes.push({ id: VOTE_ID, name: 'Vote', status: lost ? 'down' : 'ok', statusLabel: lost ? 'Silent' : 'Answers', details: ['A file in a storage bucket'], row: 1 })
  }
  for (const member of state.members) {
    if (member.vote_only) {
      if (state.leader) links.push({ from: state.leader, to: member.name, ...voteLink(state, member.name) })
    } else if (inBucket && !member.lost) {
      links.push({ from: member.name, to: VOTE_ID, ...bucketLink(state, member.name) })
    }
  }
  return { nodes, links }
}

const labelled = (part: ServerPart) => ({ status: PART[part].status, statusLabel: PART[part].label })

function voteLink(state: ClusterState, name: string): Pick<TopologyLink, 'status' | 'label'> {
  const reached = state.reached?.[name]
  return isSilent(state, name) ? { status: 'down', label: 'Cut' } : { status: 'ok', label: `${reached?.milliseconds ?? 0} ms` }
}

function bucketLink(state: ClusterState, name: string): Pick<TopologyLink, 'status' | 'label'> {
  const vote = name === state.server ? state.vote : isSilent(state, name) ? undefined : state.reached?.[name]?.own?.vote
  if (!vote) return { status: 'unknown', label: 'Not known' }
  return vote.error ? { status: 'down', label: 'Cut' } : { status: 'ok', label: `${vote.milliseconds} ms` }
}

export const CHECK_LABEL: Record<ClusterCheck['name'], string> = {
  reached: 'Reached',
  database: 'Database',
  files: 'Files',
  release: 'Release',
  clocks: 'Clocks',
  vote: 'Vote',
  internet: 'Internet and Saxo',
  disk: 'Disk',
  takeover: 'Automatic takeover',
}

/** A change of the lead, in a sentence. */
export function changeSaid(change: { from?: string; to: string; how: string }): string {
  switch (change.how) {
    case 'created':
      return `The cluster was set up on ${change.to}`
    case 'took':
      return `${change.to} took the lead: ${change.from} had stopped answering`
    case 'forced':
      return `${change.to} was made to lead by force`
    default:
      return `${change.from} gave the lead to ${change.to}`
  }
}

/** The server that has to be off before this one is made to lead by force, null when it is all the others. */
export const toBeOff = (state: ClusterState): string | null => (state.leader && state.leader !== state.server ? state.leader : null)

/** How it is that a server shows the cluster alone, and not the pages of the one that leads. */
export interface Standing {
  heading: string
  tone: 'danger' | 'info'
  title: string
  why: string
  /** Whether this server may be made to lead by force: only where its agent would take the order (`forces` of internal/cluster/agent/lead.go). */
  force: boolean
}

export function standing(view: ClusterView): Standing {
  const state = view.state!
  const { server, leader, refusal } = state
  const voteError = state.vote.error
  if (state.left_behind) {
    return { heading: `${server} was left behind`, tone: 'danger', title: `This is ${server}, which has no part in the cluster any more.`, why: refusal ?? '', force: false }
  }
  // Where the servers vote, one that is left alone may go on alone. A bucket is waited for: what it says counts for all.
  const alone = state.vote.by === 'servers' && Boolean(voteError)
  if (!leader) {
    return {
      heading: 'No server is known to lead', tone: 'danger', title: `This is ${server}, which does not know who leads.`,
      why: [refusal, voteError].filter(Boolean).join(' '), force: alone,
    }
  }
  if (leader === server) {
    if (state.leads) {
      return { heading: `${server} leads`, tone: 'info', title: `This is ${server}, which leads.`, why: 'Its pages are beginning: you sign in again once they are there.', force: false }
    }
    let why = 'It takes the lead up again, or gives it to another server: that lasts some seconds.'
    if (voteError) why = `The vote does not answer it: ${voteError} It leads again by itself once the vote does, unless another server took the lead meanwhile.`
    if (state.by_order) why = 'It was told to lead by force, which could not be done in time. It votes alone since then, and leads by such an order only: give it again.'
    return { heading: 'Nothing trades now', tone: 'danger', title: `This is ${server}, which led last.`, why, force: alone || Boolean(state.by_order) }
  }
  const waits = `This is ${server}, which waits.`
  if (!isSilent(state, leader)) {
    return leaderActs(state)
      ? {
          heading: `The pages of ${leader} do not answer`, tone: 'info', title: `${waits} ${leader} leads, and answers.`,
          why: 'Only its pages are out of reach: they may be starting again, and come back here by themselves.', force: false,
        }
      : {
          heading: 'Nothing trades now', tone: 'danger', title: `${waits} ${leader} led last, and does not trade now.`,
          why: `${view.judged?.then ?? ''} As long as ${leader} answers, ${server} cannot be made to lead by force: switch ${leader} off first.`.trim(), force: false,
        }
  }
  const own = judgedOf(view, server)
  const not = refusal || own?.why
  return {
    heading: 'No server that leads can be reached', tone: 'danger', title: `${waits} ${leader} does not answer from here.`,
    why: `${not ? `${server} has not taken over: ${not}` : `${server} is about to take the lead by itself.`} ${leader} may still trade if only the link between the two servers is cut.`,
    force: true,
  }
}

/** A key as two people read it to each other: in groups of four. */
export const keyInGroups = (key: string): string => key.replace(/(.{4})(?=.)/g, '$1 ')

/** Whether the server is still being brought to its place, after "Set up a cluster". */
export const isBeginning = (state: ClusterState | null | undefined): boolean => Boolean(state?.beginning && !state.beginning.done && !state.beginning.error)

export const EMPTY_CLUSTER: NewCluster = {
  name: '', address: '', vote_by: 'bucket', endpoint: '', region: 'auto', bucket: '', folder: '', key_id: '', secret_key: '',
}

/** What is wrong with what was typed, by field. The server checks it again, and tries the bucket. */
export function clusterErrors(typed: NewCluster): Partial<Record<keyof NewCluster, string>> {
  const errors: Partial<Record<keyof NewCluster, string>> = {}
  if (!/^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$/.test(typed.name)) errors.name = 'Small letters, digits and dashes, 32 at most.'
  if (!/^(\[[0-9a-fA-F:]+\]|[A-Za-z0-9.-]+)(:\d{1,5})?$/.test(typed.address)) errors.address = 'An address, as 203.0.113.7 or srv1.example.com.'
  if (typed.vote_by === 'bucket') {
    if (!/^https:\/\/[^\s/]+\/?$/.test(typed.endpoint)) errors.endpoint = 'An address that starts with https://, without the bucket.'
    for (const field of ['region', 'bucket', 'key_id', 'secret_key'] as const) if (!typed[field].trim()) errors[field] = 'Needed.'
  }
  return errors
}

export const joinCommand = (code: string, voteOnly: boolean): string => `watacluster join ${code} --name ${voteOnly ? 'vote' : 'srv2'}${voteOnly ? ' --vote-only' : ''}`

/** What the server gives as the end of a sentence, whole. */
export const sentence = (words: string): string => withFullStop(`${words.charAt(0).toUpperCase()}${words.slice(1)}`)
