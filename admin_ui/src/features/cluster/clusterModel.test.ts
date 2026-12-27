import { describe, expect, it } from 'vitest'

import type { ClusterState, NewCluster } from '@/lib/types'
import { answering, clusterView, members, silent, waitingView } from '@/test/cluster'

import { changeSaid, clusterErrors, clusterMap, EMPTY_CLUSTER, isBeginning, joinCommand, keyInGroups, standing, VOTE_ID } from './clusterModel'

const named = (view = clusterView()) => {
  const { nodes, links } = clusterMap(view)
  return { nodes: nodes.map((one) => `${one.name} ${one.statusLabel} ${one.row}`), links: links.map((one) => `${one.from}>${one.to} ${one.status} ${one.label}`) }
}

describe('the map of the cluster', () => {
  it('draws the servers over their vote, with what goes between them', () => {
    expect(named()).toEqual({
      nodes: ['srv1 Leads 0', 'srv2 Ready 0', 'Vote Answers 1'],
      links: ['srv1>srv2 ok In step · 9 ms', `srv1>${VOTE_ID} ok 48 ms`, `srv2>${VOTE_ID} ok 48 ms`],
    })
  })

  it('says how far a copy is behind, and what does not answer', () => {
    const behind = clusterView({ ready: '', database: { primary: true, behind: { srv2: 12_000_000 } } as ClusterState['database'] })
    expect(named(behind).links[0]).toMatch(/^srv1>srv2 warning .*behind · 9 ms$/)
    const gone = clusterView({ ready: '', reached: { srv2: silent(60) } })
    expect(named(gone).nodes[1]).toBe('srv2 Silent 0')
    expect(named(gone).links).toEqual(['srv1>srv2 down Cut', `srv1>${VOTE_ID} ok 48 ms`, `srv2>${VOTE_ID} unknown Not known`])
  })

  it('shows the leader silent, seen from the server that waits', () => {
    const view = clusterView({ server: 'srv2', leads: false, reached: { srv1: silent(60) } })
    expect(named(view).nodes[0]).toBe('srv1 Silent 0')
    expect(named(view).links[0]).toBe('srv1>srv2 down Cut')
  })

  it('says of a leader whose programs may not act that it trades nothing', () => {
    expect(named(waitingView(answering(true))).nodes[0]).toBe('srv1 Leads 0')
    expect(named(waitingView(answering(false))).nodes[0]).toBe('srv1 Not trading 0')
    expect(named(clusterView({ leads: false })).nodes[0]).toBe('srv1 Not trading 0')
    // One whose agent has just begun has said nothing of itself yet.
    expect(named(waitingView({ ...answering(true), own: undefined })).nodes[0]).toBe('srv1 Leads 0')
  })

  it('puts a server that only votes in the place of the bucket', () => {
    const view = clusterView({
      vote: { by: 'servers', milliseconds: 11, voters: 3 } as ClusterState['vote'],
      members: [...members, { name: 'vote', address: '192.0.2.3:7443', key: '', vote_only: true }],
      reached: { ...clusterView().state!.reached, vote: { ...silent(1), milliseconds: 12 } },
    })
    expect(named(view).nodes).toEqual(['srv1 Leads 0', 'srv2 Ready 0', 'vote Votes 1'])
    expect(named(view).links[1]).toBe('srv1>vote ok 12 ms')
  })
})

describe('how a server that shows the cluster alone stands', () => {
  const byServers = { by: 'servers' as const, milliseconds: 0 }
  const lost = { ...byServers, error: 'The servers that vote do not answer.' }
  const cut = { by: 'bucket' as const, milliseconds: 0, error: 'The bucket does not answer.' }

  it('offers the lead by force only where the agent would take the order', () => {
    const cases: [string, ReturnType<typeof clusterView>, string, boolean][] = [
      ['the leader is gone', waitingView(silent(60)), 'No server that leads can be reached', true],
      ['the leader trades, its pages alone are away', waitingView(answering(true)), 'The pages of srv1 do not answer', false],
      ['the leader answers, and trades no more', waitingView(answering(false)), 'Nothing trades now', false],
      ['it led last, and waits for the bucket', clusterView({ leads: false, vote: cut }), 'Nothing trades now', false],
      ['it led last, and the others that vote are gone', clusterView({ leads: false, vote: lost }), 'Nothing trades now', true],
      ['it led last, and takes the lead up again', clusterView({ leads: false, vote: byServers }), 'Nothing trades now', false],
      ['it led last, and could not lead by force in time', clusterView({ leads: false, vote: byServers, by_order: true }), 'Nothing trades now', true],
      ['it leads, and its pages begin', clusterView(), 'srv1 leads', false],
      ['nothing is known, and the bucket does not answer', clusterView({ leads: false, leader: undefined, vote: cut }), 'No server is known to lead', false],
      ['nothing is known, and the others that vote are gone', clusterView({ leads: false, leader: undefined, vote: lost }), 'No server is known to lead', true],
      ['it was left behind', clusterView({ leads: false, leader: undefined, left_behind: true, vote: lost, refusal: 'It has to join again.' }), 'srv1 was left behind', false],
    ]
    expect(cases.map(([when, view]) => [when, standing(view).heading, standing(view).force])).toEqual(cases.map(([when, , heading, force]) => [when, heading, force]))
  })

  it('says why it has not taken over, and that it will only when it will', () => {
    expect(standing(waitingView(silent(60))).why).toMatch(/^srv2 is about to take the lead by itself\. srv1 may still trade/)
    expect(standing(waitingView(silent(60), { refusal: 'Automatic takeover is switched off.' })).why).toMatch(/^srv2 has not taken over: Automatic takeover is switched off\. /)
    // Its rules have nothing against it, but the vote does not answer it.
    const judged = { ...clusterView().judged!, servers: [{ name: 'srv2', able: false, why: 'It does not reach the vote. The bucket does not answer.', checks: [] }] }
    expect(standing(waitingView(silent(60), { vote: cut }, { judged })).why).toMatch(/^srv2 has not taken over: It does not reach the vote\. The bucket does not answer\. /)
    expect(standing(waitingView(answering(false), {}, { judged: { ...judged, then: 'It leads again by itself once the vote answers it.' } })).why).toBe(
      'It leads again by itself once the vote answers it. As long as srv1 answers, srv2 cannot be made to lead by force: switch srv1 off first.',
    )
  })
})

describe('what is said and typed', () => {
  it('says each change of the lead', () => {
    expect(changeSaid({ to: 'srv1', how: 'created' })).toBe('The cluster was set up on srv1')
    expect(changeSaid({ from: 'srv1', to: 'srv2', how: 'took' })).toBe('srv2 took the lead: srv1 had stopped answering')
    expect(changeSaid({ from: 'srv2', to: 'srv1', how: 'given' })).toBe('srv2 gave the lead to srv1')
    expect(changeSaid({ from: 'srv1', to: 'srv2', how: 'forced' })).toBe('srv2 was made to lead by force')
  })

  it('groups a key, and writes the command of a server that joins', () => {
    expect(keyInGroups('ab12cd34e')).toBe('ab12 cd34 e')
    expect(joinCommand('wata-x', false)).toBe('watacluster join wata-x --name srv2')
    expect(joinCommand('wata-x', true)).toBe('watacluster join wata-x --name vote --vote-only')
  })

  it('refuses what cannot be a cluster, the bucket only where one votes', () => {
    expect(Object.keys(clusterErrors(EMPTY_CLUSTER)).sort()).toEqual(['address', 'bucket', 'endpoint', 'key_id', 'name', 'secret_key'])
    const servers: NewCluster = { ...EMPTY_CLUSTER, name: 'srv1', address: 'srv1.example.com:7443', vote_by: 'servers' }
    expect(clusterErrors(servers)).toEqual({})
    expect(clusterErrors({ ...servers, address: '[2001:db8::1]' })).toEqual({})
    expect(Object.keys(clusterErrors({ ...servers, name: 'Srv 1', address: 'https://srv1' }))).toEqual(['name', 'address'])
    expect(Object.keys(clusterErrors({ ...servers, vote_by: 'bucket', endpoint: 'http://x', bucket: 'b', key_id: 'k', secret_key: 's' }))).toEqual(['endpoint'])
  })

  it('knows a set-up under way from one that was cut short', () => {
    const at = { lines: [], at: '' }
    expect(isBeginning(clusterView({ beginning: { ...at, done: false } }).state)).toBe(true)
    expect(isBeginning(clusterView({ beginning: { ...at, done: false, error: 'No.' } }).state)).toBe(false)
    expect(isBeginning(clusterView().state)).toBe(false)
  })
})
