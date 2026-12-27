import type { ClusterMember, ClusterOwn, ClusterState, ClusterView } from '@/lib/types'

export const NOW = '2026-12-26T12:00:00Z'
const AGO = (seconds: number) => new Date(Date.parse(NOW) - seconds * 1000).toISOString()

export const KEY = 'ab12'.repeat(16)
const MACHINE = { disk_free_percent: 74, memory_free_percent: 48, containers: [{ name: 'trader1', state: 'running', release: '1.3.0', since: 'Up 5 days' }] }
const VOTE = { by: 'bucket' as const, at: AGO(1), milliseconds: 48 }
const OWN = { at: NOW, online: true, saxo: true, vote: VOTE, machine: MACHINE } as ClusterOwn

export const members: ClusterMember[] = [
  { name: 'srv1', address: '192.0.2.1:7443', key: KEY },
  { name: 'srv2', address: '192.0.2.2:7443', key: KEY },
]

/** Two servers that vote in a bucket, all well, as the one that leads sees them. */
export function clusterView(changes: Partial<ClusterState> = {}, more: Partial<ClusterView> = {}): ClusterView {
  return {
    available: true, error: null, actions_enabled: true, holds: null,
    judged: {
      title: 'srv1 leads. srv2 is ready to take over.', then: 'If srv1 stopped now, srv2 would lead after about 20 s.', trouble: '', grave: false,
      servers: [{ name: 'srv2', able: true, checks: [{ name: 'database', state: 'pass', detail: 'Its copy holds every confirmed write.' }] }],
    },
    state: {
      at: NOW, server: 'srv1', release: '1.3.0', leads: true, online: true, leader: 'srv1', term: 1, ready: 'srv2', saxo: true, vote: VOTE, members,
      reached: { srv2: { at: AGO(2), milliseconds: 9, release: '1.3.0', saxo: true, ahead_milliseconds: 3, own: OWN } },
      history: [{ at: AGO(86_400), term: 1, to: 'srv1', how: 'created' }],
      database: { primary: true, behind: { srv2: 0 } }, machine: MACHINE, ...changes,
    } as ClusterState,
    ...more,
  }
}

/** What srv2, which waits, sees: srv1 as the one that leads. */
export function waitingView(srv1: NonNullable<ClusterState['reached']>[string], changes: Partial<ClusterState> = {}, more: Partial<ClusterView> = {}): ClusterView {
  return clusterView({ server: 'srv2', leads: false, reached: { srv1 }, database: { primary: false }, ...changes }, more)
}

/** A server that answers, whose programs may act or not. */
export const answering = (leads: boolean) => ({ at: AGO(2), milliseconds: 9, release: '1.3.0', saxo: true, ahead_milliseconds: 0, own: { ...OWN, leads } })

export const silent = (seconds: number) => ({ at: AGO(seconds), milliseconds: 5000, ahead_milliseconds: 0, error: 'no route to host' })
