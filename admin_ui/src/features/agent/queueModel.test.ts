import { describe, expect, it } from 'vitest'

import type { QueueItem } from '@/lib/types'

import {
  asYours, criteriaSaid, draftProblem, emptyDraft, filedBy, filedByTask, hypothesisFromAutopsy, inGivenOrder, moveOf, parseDays,
  sourceRun, splitQueue,
} from './queueModel'

function item(id: string, by = 'operator', state: QueueItem['state'] = 'waiting', extra: Partial<QueueItem> = {}): QueueItem {
  return {
    id, title: id, hypothesis: 'h', family: 'f', rationale: null, criteria: [], motivated_by: [], by, conversation_from: null,
    state, order: 0, created_at: '2026-11-20T10:00:00Z', updated_at: null, conversation: null, experiment: null,
    conclusion: null, ...extra,
  }
}

describe('the research queue, in words', () => {
  it('says who filed a hypothesis and what it came from', () => {
    expect(filedBy(item('a'))).toBe('You')
    expect(filedBy(item('a', 'operator', 'waiting', { source: 'autopsy:20261114-113341-aa2d8f' }))).toBe('You, from a run’s autopsy')
    expect(sourceRun(item('a', 'operator', 'waiting', { source: 'autopsy:20261114-113341-aa2d8f' }))).toBe('20261114-113341-aa2d8f')
    expect(filedBy(item('b', 'agent:20261120-180000-abcdef'))).toBe('A research task')
    // One Claude concluded from outside WATA: named by its token, its task the conversation it came from.
    const claudes = item('c', 'claude:claude-mac', 'waiting', { conversation_from: '20261222-080000-abcdef' })
    expect([filedBy(claudes), filedByTask(claudes)]).toEqual(['Claude (claude-mac), in a research task', '20261222-080000-abcdef'])
    expect([filedByTask(item('a')), filedByTask(item('b', 'agent:20261120-180000-abcdef'))]).toEqual([null, '20261120-180000-abcdef'])
    expect(criteriaSaid([{ figure: 'edge_t', bound: 'at_least', value: 2.6 }, { figure: 'pbo', bound: 'at_most', value: 0.5 }]))
      .toBe('edge t at least 2.6; pbo at most 0.5')
  })

  it('splits what waits from the others, and takes a task’s as the operator’s, last of theirs', () => {
    const { waiting, others } = splitQueue([item('a'), item('b'), item('c'), item('t', 'agent:x'), item('d', 'operator', 'done')])

    expect(waiting.map((entry) => entry.id)).toEqual(['a', 'b', 'c', 't'])
    expect(others.map((entry) => entry.id)).toEqual(['d'])
    expect(asYours(waiting)).toBe(3)
  })

  it('says which of the operator’s moved, and its place among the others of theirs', () => {
    const [a, b, c, d] = ['a', 'b', 'c', 'd'].map((id) => item(id))
    const said = (theirs: QueueItem[], shown: QueueItem[]) => {
      const moved = moveOf(theirs, shown)
      return moved && [moved.item.id, moved.move, moved.order.join('')]
    }

    expect(said([a, b, c, d], [c, a, b, d])).toEqual(['c', 0, 'cabd'])
    expect(said([a, b, c, d], [b, c, d, a])).toEqual(['a', 3, 'bcda'])
    expect(said([a, b, c, d], [a, c, d, b])).toEqual(['b', 3, 'acdb'])
    // One up, or the one above it down: the same order either way.
    expect(said([a, b, c, d], [a, c, b, d])).toEqual(['c', 1, 'acbd'])
    expect(said([a, b, c, d], [a, b, c, d])).toBeNull()
    // One being dropped, off the page, still waits on the server: it counts.
    expect(said([a, b, c, d], [a, d, c])).toEqual(['d', 1, 'adbc'])
    expect(said([a, b, c, d], [c, d, b])).toEqual(['b', 3, 'acdb'])
  })

  it('holds the order given until the queue is read again, one filed meanwhile after them', () => {
    const items = [item('a'), item('b'), item('new')]
    expect(inGivenOrder(items, null)).toBe(items)
    expect(inGivenOrder(items, ['b', 'a']).map((entry) => entry.id)).toEqual(['b', 'a', 'new'])
  })

  it('checks the form before it is sent', () => {
    const draft = { ...emptyDraft(), title: 'Gap fill', hypothesis: 'The gap fills by 10:30', family: 'gaps' }

    expect(draftProblem(emptyDraft())).toBe('Give it a title')
    expect(draftProblem({ ...draft, family: ' ' })).toBe('Name its family of ideas')
    expect(draftProblem({ ...draft, motivated_by: parseDays('2026-11-11, 11/12') })).toBe('11/12 is not a day (YYYY-MM-DD)')
    expect(draftProblem({ ...draft, motivated_by: parseDays(' 2026-11-11 2026-11-12,') })).toBeNull()
  })

  it('makes a hypothesis of what a run’s autopsy found held', () => {
    const held = { name: 'move_15', said: 'The index’s move over 15 minutes at or above 4', q: 0.04, sentence: 'Trades entered after a move over 15 minutes at or above 4 made more.' }
    const draft = hypothesisFromAutopsy(held, { choose_days: ['2026-10-15', '2026-11-03'], test_days: ['2026-11-04', '2026-11-13'] },
      { id: '20261114-113341-aa2d8f', name: 'Kernel VWAP', family: 'kernel-avg-vwap' })

    expect(draft.title).toBe('The index’s move over 15 minutes at or above 4')
    expect(draft.hypothesis).toBe(held.sentence)
    expect(draft.family).toBe('kernel-avg-vwap')
    expect(draft.source).toBe('autopsy:20261114-113341-aa2d8f')
    expect(draft.rationale).toContain('chosen on 2026-10-15 to 2026-11-03, held on 2026-11-04 to 2026-11-13 (q 0.04)')
    expect(hypothesisFromAutopsy(held, {}, { id: 'r', name: null, family: null }).family).toBe('autopsy')
  })
})
