// What Claude did on a research task from outside WATA, in the task's panel: the backtests it asked for, and what it
// noted after each iteration, the newest first, the earlier ones folded.

import { AIResponse, AIResponseContent, Disclosure, formatDateTime } from 'ioiti-ui'

import { useSession } from '@/features/auth/auth-context'
import { RunPeekLink } from '@/features/backtests/RunPeek'
import type { AgentClaudeWork, AgentTask } from '@/lib/types'

import { claudeDid, claudeNamed, claudeWorks, linesKept } from './claudeWork'
import type { ClaudeDid } from './claudeWork'

const SHOWN = 3

function Notes({ notes, timezone }: { notes: ClaudeDid['notes']; timezone: string }) {
  return (
    <ol className="space-y-3">
      {notes.map((note, place) => (
        <li key={`${note.at}-${place}`} className="space-y-1">
          <p className="text-xs text-muted-foreground">
            {claudeNamed(note.via)}, {formatDateTime(note.at, timezone, false)}
          </p>
          <AIResponse content={linesKept(note.text)} className="p-3 shadow-none sm:p-4">
            <AIResponseContent />
          </AIResponse>
        </li>
      ))}
    </ol>
  )
}

export function ClaudeWorkView({ lines, task }: { lines: AgentClaudeWork[]; task: AgentTask }) {
  const { timezone } = useSession()
  const did = claudeDid(lines)
  const earlier = did.notes.slice(SHOWN)

  return (
    <section aria-label="What Claude did" className="space-y-3 text-sm">
      <p className="font-medium text-foreground">What Claude did</p>
      {did.question && claudeWorks(task) && (
        <p className="text-text-secondary">
          The agent had asked: “{did.question.question}” Claude asks you in its own conversation.
        </p>
      )}
      {did.runs.length > 0 && (
        <p className="flex flex-wrap gap-x-2 gap-y-1">
          <span className="text-muted-foreground">Backtests:</span>
          {did.runs.map((run) => <RunPeekLink key={run} id={run} className="underline">{run}</RunPeekLink>)}
        </p>
      )}
      {did.notes.length > 0
        ? <Notes notes={did.notes.slice(0, SHOWN)} timezone={timezone} />
        : <p className="text-muted-foreground">{claudeWorks(task) ? 'Nothing noted yet.' : 'It noted nothing.'}</p>}
      {earlier.length > 0 && (
        <Disclosure summary={earlier.length === 1 ? 'One note before these' : `${earlier.length} notes before these`}>
          <Notes notes={earlier} timezone={timezone} />
        </Disclosure>
      )}
    </section>
  )
}
