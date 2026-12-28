// A research task on its conversation's page: its goal and budget, what it spent of each, the question it waits
// for an answer to (its choices, or the operator's own words), how it ended (its conclusion, the runs it kept, what to
// try next), and its stop. One worker at a time: the agent, or Claude from outside WATA (what it noted and ran, and the
// button that lets the agent go on with it).

import {
  Alert, AlertDescription, Badge, Button, Field, formatDateTime, Hint, Meter, Panel, Textarea, useDescribeError, useNow,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { MessageCircleQuestion, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import { RunPeekLink } from '@/features/backtests/RunPeek'
import { api } from '@/lib/api'
import type { AgentConversation, AgentQuestion, AgentTask } from '@/lib/types'

import { claudeBy, claudeNamed, claudeWorks } from './claudeWork'
import { ClaudeWorkView } from './ClaudeWorkView'
import { HandOverDialog } from './HandOverDialog'
import { costText, taskLabel, taskShares, taskTone } from './model'
import { conversationKey } from './useConversation'

function Spent({ label, said, share }: { label: string; said: string; share: number }) {
  return (
    <div className="space-y-1">
      <p className="flex justify-between gap-2 text-xs">
        <span className="text-muted-foreground">{label}</span>
        <span className="tabular-nums text-foreground">{said}</span>
      </p>
      <Meter ratio={share} label={`${label}: ${said}`} tone={share >= 1 ? 'danger' : share >= 0.8 ? 'warning' : 'neutral'} />
    </div>
  )
}

/** The question the task waits on: a choice to click, or the operator's own words. */
function Question({ conversation, question }: { conversation: AgentConversation; question: AgentQuestion }) {
  const { timezone } = useSession()
  const describe = useDescribeError()
  const [own, setOwn] = useState('')
  const answer = useAction({
    mutationFn: (said: string) => api.answerAgentTask(conversation.id, said),
    invalidates: [conversationKey(conversation.id), ['agent-conversations']],
    failure: 'inline',
    onSuccess: () => setOwn(''),
  })
  return (
    <section aria-label="Its question" className="space-y-3 rounded-lg border border-border bg-surface p-3 text-sm accent:border-(--brand)">
      <p className="flex items-center gap-1.5 font-medium text-foreground">
        <MessageCircleQuestion aria-hidden className="size-4" /> It asks you, and waits
      </p>
      <p className="whitespace-pre-wrap text-foreground">{question.question}</p>
      <p className="text-xs text-text-secondary">{question.why}</p>
      {question.choices.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {question.choices.map((choice) => (
            <Button key={choice} size="sm" variant="outline" disabled={answer.isPending} onClick={() => answer.mutate(choice)}>
              {choice}
            </Button>
          ))}
        </div>
      )}
      <form className="space-y-2" onSubmit={(event) => { event.preventDefault(); if (own.trim()) answer.mutate(own.trim()) }}>
        <Field label={question.choices.length > 0 ? 'Or in your own words' : 'Your answer'}>
          <Textarea value={own} rows={2} maxLength={2000} onChange={(event) => setOwn(event.target.value)} />
        </Field>
        <Button type="submit" size="sm" disabled={!own.trim()} pending={answer.isPending}>Answer</Button>
      </form>
      <p className="text-xs text-muted-foreground">
        Asked {formatDateTime(question.asked_at, timezone, false)}. Its hours do not count while it waits; unanswered for
        two days, it ends.
      </p>
      {answer.error && <Alert tone="danger" role="alert"><AlertDescription>{describe(answer.error)}</AlertDescription></Alert>}
    </section>
  )
}

/** Under the panel's title: who works on it and until when, or when and by whom it was concluded. */
function standing(task: AgentTask, timezone: string): string | undefined {
  if (task.state !== 'working') {
    if (!task.ended_at) return undefined
    const by = claudeBy(task.conclusion?.by)
    return `${task.state === 'done' ? 'Done' : 'Ended'} ${formatDateTime(task.ended_at, timezone, false)}${by ? `, by ${by}` : ''}.`
  }
  const until = formatDateTime(task.deadline, timezone, false)
  return claudeWorks(task)
    ? `${claudeNamed(task.claude?.via)} works on it from outside WATA, which costs none of its dollars: no backtest of it starts after ${until}.`
    : `It works alone until it says it is done: no request of it starts after ${until}.`
}

export function TaskPanel({ conversation, task }: { conversation: AgentConversation; task: AgentTask }) {
  const { timezone } = useSession()
  const describe = useDescribeError()
  const now = useNow(30_000)
  const [handing, setHanding] = useState(false)
  const stop = useAction({
    mutationFn: () => api.stopAgentTask(conversation.id),
    invalidates: [conversationKey(conversation.id), ['agent-conversations']],
    failure: 'inline',
  })
  const shares = taskShares(task, now)
  const conclusion = task.conclusion
  const claudes = claudeWorks(task)
  const over = Date.parse(task.deadline) <= now
  const work = conversation.claude_work ?? []

  return (
    <Panel
      title="Research task"
      description={standing(task, timezone)}
      action={
        <span className="flex flex-wrap items-center justify-end gap-2">
          <Badge variant="soft" tone={taskTone(task)} done={task.state === 'done'}>{taskLabel(task)}</Badge>
          {claudes && (
            <Hint content={over ? 'Its hours are over: Claude concludes it, or another task goes on from it' : undefined} wrap={over}>
              <Button size="sm" variant="outline" leftIcon={<Play className="size-3.5" />} disabled={over}
                onClick={() => setHanding(true)}>
                Let the AI agent go on
              </Button>
            </Hint>
          )}
          {task.state === 'working' && (
            <Button size="sm" variant="outline" leftIcon={<Square className="size-3.5" />} pending={stop.isPending}
              onClick={() => stop.mutate()}>
              Stop the task
            </Button>
          )}
        </span>
      }
    >
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-3">
          {/* A task Claude made has none until the agent is given some. */}
          <Spent label="Dollars" said={task.budget.usd > 0 ? `${costText(task.spent_usd)} of ${costText(task.budget.usd)}` : 'None spent'}
            share={task.budget.usd > 0 ? shares.usd : 0} />
          <Spent label="Backtests" said={`${task.backtests} of ${task.budget.backtests}`} share={shares.backtests} />
          <Spent label="Time" said={`${task.budget.hours} h at most`} share={shares.time} />
        </div>
        {task.state === 'working' && task.handover && !claudes && (
          <Alert tone="info">
            <AlertDescription>
              {claudeNamed(task.handover.via)} asked for this task: it goes on with it once the request under way ends.
            </AlertDescription>
          </Alert>
        )}
        {task.goal && conversation.requests.length === 0 && (
          <div className="space-y-1 text-sm">
            <p className="font-medium text-foreground">Its goal</p>
            <p className="whitespace-pre-wrap text-text-secondary">{task.goal}</p>
          </div>
        )}
        {(task.follows || task.followed_by) && (
          <p className="text-sm text-text-secondary">
            {task.follows && (
              <>It goes on from <Link className="underline underline-offset-2" to={`/agent/${encodeURIComponent(task.follows)}`}>an earlier task</Link>. </>
            )}
            {task.followed_by && (
              <><Link className="underline underline-offset-2" to={`/agent/${encodeURIComponent(task.followed_by)}`}>Another task</Link> goes on from it.</>
            )}
          </p>
        )}
        {task.state === 'working' && task.question && <Question conversation={conversation} question={task.question} />}
        {task.state === 'ended' && task.ended_because && (
          <p className="text-sm text-text-secondary">It ended: {task.ended_because}.</p>
        )}
        {conclusion && (
          <div className="space-y-2 rounded-lg border border-border bg-surface p-3 text-sm">
            <p className="font-medium text-foreground">{claudeBy(conclusion.by) ? "Claude's conclusion" : 'Its conclusion'}</p>
            <p className="whitespace-pre-wrap text-text-secondary">{conclusion.conclusion}</p>
            {conclusion.runs_kept.length > 0 && (
              <p className="flex flex-wrap gap-x-2 gap-y-1">
                <span className="text-muted-foreground">Runs kept:</span>
                {conclusion.runs_kept.map((run) => <RunPeekLink key={run} id={run} className="underline">{run}</RunPeekLink>)}
              </p>
            )}
            {conclusion.next_steps && <p className="text-text-secondary"><span className="text-muted-foreground">Next: </span>{conclusion.next_steps}</p>}
            {(conclusion.next_hypotheses?.length ?? 0) > 0 && (
              <p className="text-text-secondary">
                <span className="text-muted-foreground">Left for the </span>
                <Link className="underline underline-offset-2" to="/agent/queue">research queue</Link>
                <span className="text-muted-foreground">: </span>
                {conclusion.next_hypotheses!.map((each) => each.title).join('; ')}
              </p>
            )}
          </div>
        )}
        {work.length > 0 && <ClaudeWorkView lines={work} task={task} />}
        {stop.error && (
          <Alert tone="danger" role="alert"><AlertDescription>{describe(stop.error)}</AlertDescription></Alert>
        )}
        {handing && claudes && (
          <HandOverDialog conversation={conversation} task={task} open onClose={() => setHanding(false)} />
        )}
      </div>
    </Panel>
  )
}
