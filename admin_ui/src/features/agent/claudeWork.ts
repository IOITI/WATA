// A research task Claude works on from outside WATA (src/admin/agent/shared_tasks.py: Claude Desktop, through the MCP
// endpoint), as the pages say it: who works on it, what Claude noted and ran, why the agent is asked nothing
// meanwhile, and what is left when the operator lets the agent go on with it. Pure.

import type { AgentClaudeWork, AgentQuestion, AgentTask } from '@/lib/types'

/** Claude from outside WATA, by the name of the token it calls with. */
export function claudeNamed(via: string | null | undefined): string {
  return via ? `Claude (${via})` : 'Claude'
}

/** Who made or filed something, when it was Claude ("claude:claude-mac"); null for the operator, the agent, the admin. */
export function claudeBy(by: string | null | undefined): string | null {
  return by?.startsWith('claude:') ? claudeNamed(by.slice('claude:'.length)) : null
}

/** Claude works on the task now: one worker at a time, so the agent is asked nothing in it. */
export function claudeWorks(task: Pick<AgentTask, 'state' | 'worker'> | null | undefined): boolean {
  return task?.state === 'working' && task.worker === 'claude'
}

/** Why the agent cannot be asked in a conversation: Claude works on its task; or null. */
export function claudeHolds(task: AgentTask | null | undefined): string | null {
  if (!claudeWorks(task)) return null
  return `${claudeNamed(task!.claude?.via)} works on this task from outside WATA: let the AI agent go on with it first, or ask in a new conversation.`
}

export interface ClaudeDid {
  /** The newest first. */
  notes: { at: string; via: string | null; text: string }[]
  /** In the order they were asked. */
  runs: string[]
  /** What the agent asked in its last request before Claude took the task: Claude's to ask in its own conversation. */
  question: Pick<AgentQuestion, 'question' | 'choices' | 'why'> | null
}

/** What Claude did on a task, from its journal. */
export function claudeDid(lines: AgentClaudeWork[] | null | undefined): ClaudeDid {
  const did: ClaudeDid = { notes: [], runs: [], question: null }
  for (const line of lines ?? []) {
    if (line.event === 'note') did.notes.unshift({ at: line.at, via: line.via, text: line.text })
    else if (line.event === 'run') did.runs.push(line.run)
    else if (line.event === 'took') did.question = line.question ?? null
  }
  return did
}

/** What holds its own lines in Markdown: a heading, a list, a quote, a block of code, the rows of a table. */
const BLOCK = /^\s*(?:```|#{1,4}\s|[-*+]\s|\d+[.)]\s|>)|\|/

/** A note with its lines kept: Claude writes a fact a line, which Markdown would run together into one paragraph. */
export function linesKept(text: string): string {
  const kept: string[] = []
  let fenced = false
  for (const line of text.split('\n')) {
    const before = kept.at(-1) ?? ''
    if (!fenced && before.trim() && line.trim() && !BLOCK.test(before) && !BLOCK.test(line)) kept.push('')
    if (/^\s*```/.test(line)) fenced = !fenced
    kept.push(line)
  }
  return kept.join('\n')
}

/** What the agent would go on with: the task's backtests and time not used yet. */
export function leftOf(task: AgentTask, now: number): { backtests: number; milliseconds: number } {
  return {
    backtests: Math.max(0, task.budget.backtests - task.backtests),
    milliseconds: Math.max(0, Date.parse(task.deadline) - now),
  }
}

/** The dollars offered to the agent as it goes on: what the task was given and is not spent, else a few. */
export function dollarsOffered(task: AgentTask, most: number | undefined): number {
  const left = Math.floor((task.budget.usd - task.spent_usd) * 100) / 100
  return Math.min(left >= 0.5 ? left : 5, most ?? 5)
}
