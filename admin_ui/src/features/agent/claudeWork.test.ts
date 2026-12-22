import { describe, expect, it } from 'vitest'

import type { AgentClaudeWork, AgentTask } from '@/lib/types'

import { claudeBy, claudeDid, claudeHolds, claudeNamed, claudeWorks, dollarsOffered, leftOf, linesKept } from './claudeWork'
import { askedBy, conversationSaid, taskLabel } from './model'

const TASK: AgentTask = {
  goal: 'Halve the fall of 2 Nov', budget: { usd: 0, backtests: 40, hours: 10 }, state: 'working', worker: 'claude',
  claude: { via: 'claude-mac', since: '2026-12-22T08:00:00Z' }, started_at: '2026-12-22T08:00:00Z',
  deadline: '2026-12-22T18:00:00Z', spent_usd: 0, backtests: 3,
}

describe('a research task Claude works on, in words', () => {
  it('names Claude by its token, and nobody else', () => {
    expect([claudeNamed('claude-mac'), claudeNamed(null)]).toEqual(['Claude (claude-mac)', 'Claude'])
    expect(claudeBy('claude:claude-mac')).toBe('Claude (claude-mac)')
    expect([claudeBy('operator'), claudeBy('agent:20261120-180000-abcdef'), claudeBy('10.8.0.2'), claudeBy(null)])
      .toEqual([null, null, null, null])
    expect([askedBy('claude:claude-mac'), askedBy('routine:r0a1b2c3d'), askedBy('10.8.0.2')])
      .toEqual(['Claude (claude-mac)', 'Routine', null])
  })

  it('holds the agent back while Claude works on it, and only then', () => {
    expect(claudeWorks(TASK)).toBe(true)
    expect(claudeHolds(TASK)).toMatch(/^Claude \(claude-mac\) works on this task from outside WATA/)
    // A task of before has no worker: the agent's.
    for (const task of [{ ...TASK, state: 'done' as const }, { ...TASK, worker: 'agent' as const }, { ...TASK, worker: undefined }, null]) {
      expect([claudeWorks(task), claudeHolds(task)]).toEqual([false, null])
    }
    expect([taskLabel(TASK), taskLabel({ state: 'done', worker: 'claude' }), taskLabel({ state: 'working' })])
      .toEqual(['Claude works on it', 'Task done', 'Task working'])
  })

  it('says where a conversation stands when the agent was asked nothing in it', () => {
    expect(conversationSaid('idle', null, TASK)).toEqual({ label: 'With Claude', tone: 'neutral' })
    // Taken from the agent: its last request's outcome no longer says where it stands.
    expect(conversationSaid('idle', 'done', TASK).label).toBe('With Claude')
    expect(conversationSaid('idle', null, { ...TASK, state: 'done' })).toEqual({ label: 'Concluded', tone: 'success' })
    expect(conversationSaid('idle', null, { ...TASK, state: 'ended' })).toEqual({ label: 'Ended', tone: 'warning' })
    // Any other conversation, as before.
    expect(conversationSaid('idle', 'limit')).toEqual({ label: 'At its limits', tone: 'warning' })
    expect(conversationSaid('running', 'done', { ...TASK, worker: 'agent' })).toEqual({ label: 'Working', tone: 'neutral' })
  })

  it('reads its journal: the notes newest first, the runs in order, the question the agent left at the last take', () => {
    const lines: AgentClaudeWork[] = [
      { at: '2026-12-22T08:00:00Z', event: 'took', via: 'claude-mac', from: null },
      { at: '2026-12-22T08:10:00Z', event: 'note', via: 'claude-mac', text: 'First' },
      { at: '2026-12-22T08:20:00Z', event: 'run', via: 'claude-mac', run: '20261222-082000-aaaaaa', tool: 'backtest_start' },
      { at: '2026-12-22T08:30:00Z', event: 'handed', to: 'agent', by: '10.8.0.2', usd: 2 },
      { at: '2026-12-22T09:00:00Z', event: 'took', via: 'claude-mac', from: 'agent',
        question: { question: 'Which first?', choices: ['A', 'B'], why: 'Each costs half.' } },
      { at: '2026-12-22T09:10:00Z', event: 'run', via: 'claude-mac', run: '20261222-091000-bbbbbb', tool: 'backtest_derive' },
      { at: '2026-12-22T09:20:00Z', event: 'note', via: 'claude-mac', text: 'Second' },
    ]
    const did = claudeDid(lines)

    expect(did.notes.map((note) => note.text)).toEqual(['Second', 'First'])
    expect(did.runs).toEqual(['20261222-082000-aaaaaa', '20261222-091000-bbbbbb'])
    expect(did.question?.question).toBe('Which first?')
    expect(claudeDid(undefined)).toEqual({ notes: [], runs: [], question: null })
  })

  it('keeps the lines of a note, and leaves alone what holds its own', () => {
    expect(linesKept('Iteration 1\nFailing days: 11 Dec\n\n**Next**: caps off')).toBe('Iteration 1\n\nFailing days: 11 Dec\n\n**Next**: caps off')
    for (const text of [
      'One line.', '- 11 Dec\n- 14 Dec\nThen 15 Dec', '1. first\n2. second', '# Iteration 1\nIts days', '> said\n> twice',
      'Before:\n| Day | Result |\n|---|---|\n| 11 Dec | -0.8 |', '```\na = 1\nb = 2\n```',
    ]) expect(linesKept(text)).toBe(text)
  })

  it('says what is left for the agent, and offers it the dollars not spent', () => {
    expect(leftOf(TASK, Date.parse('2026-12-22T15:30:00Z'))).toEqual({ backtests: 37, milliseconds: 9_000_000 })
    expect(leftOf({ ...TASK, backtests: 41 }, Date.parse('2026-12-23T00:00:00Z'))).toEqual({ backtests: 0, milliseconds: 0 })
    // None given: a few, never more than a task may have.
    expect([dollarsOffered(TASK, 20), dollarsOffered(TASK, 3), dollarsOffered(TASK, undefined)]).toEqual([5, 3, 5])
    expect(dollarsOffered({ ...TASK, budget: { ...TASK.budget, usd: 10 }, spent_usd: 1.234 }, 20)).toBe(8.76)
    expect(dollarsOffered({ ...TASK, budget: { ...TASK.budget, usd: 10 }, spent_usd: 9.9 }, 20)).toBe(5)
  })
})
