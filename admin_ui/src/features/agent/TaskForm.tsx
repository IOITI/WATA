// A research task: a goal the agent works on alone, request after request, within the budget chosen here (each
// part at most the settings' max_task_*) and the month's, with what it is given to work on (the paperclip: WATA's
// things and files, useAttachments). It goes on whether the page stays open or not; it is followed, and stopped,
// from its conversation, and its end said on Telegram when asked.

import { Alert, AlertDescription, Button, Field, Fold, Hint, ItemList, NumberInput, Textarea, useDescribeError } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { FlaskConical } from 'lucide-react'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { AgentChoice } from '@/lib/types'

import { AttachMenu } from './AttachMenu'
import { PendingChips } from './AttachedChips'
import { sendBlocked } from './attachments'
import { ChoiceMenus } from './ChoiceMenus'
import { askRefusal, choiceOf, taskDefaults } from './model'
import { TellToggle } from './TellToggle'
import { useAttachments } from './useAttachments'
import { useAgentState } from './useConversation'

const MAX_GOAL = 8000

export function TaskForm({ onStarted, initial }: {
  onStarted: (id: string) => void
  /** What another page fills it in with, the reader's to change before it starts. */
  initial?: { goal: string; backtests: number }
}) {
  const describe = useDescribeError()
  const state = useAgentState()
  const limits = state.data?.tasks
  const defaults = taskDefaults(limits)
  const [goal, setGoal] = useState(initial?.goal ?? '')
  const [usd, setUsd] = useState<number | null>(defaults.usd)
  const [backtests, setBacktests] = useState<number | null>(initial?.backtests ?? defaults.backtests)
  const [hours, setHours] = useState<number | null>(defaults.hours)
  const [chosen, setChosen] = useState<AgentChoice | null>(null)
  const [tell, setTell] = useState(false)
  const attachments = useAttachments()
  const choice = chosen ?? choiceOf(state.data, null)
  const model = state.data?.models?.find((candidate) => candidate.id === choice?.model)
  const start = useAction({
    mutationFn: () => api.startAgentTask({
      goal: goal.trim(), budget: { usd: usd ?? 0, backtests: backtests ?? 0, hours: hours ?? 0 },
      model: choice?.model, effort: choice?.effort, tell, attach: attachments.attach.length ? attachments.attach : undefined,
    }),
    invalidates: [['agent'], ['agent-conversations']],
    failure: 'inline',
    onSuccess: (made) => {
      attachments.clear()
      onStarted(made.id)
    },
  })
  const refusal = askRefusal(state.data)
  const missing = !goal.trim() ? 'Say what the task is for' : usd === null || backtests === null || hours === null ? 'Give it a budget' : null
  const why = refusal ?? missing ?? sendBlocked(attachments.pending, model)

  return (
    <form className="space-y-3" onSubmit={(event) => { event.preventDefault(); if (!why) start.mutate() }}>
      <Field label="Its goal">
        <Textarea value={goal} maxLength={MAX_GOAL} rows={initial ? 10 : 3} onChange={(event) => setGoal(event.target.value)}
          placeholder="e.g. Find whether a slower fast line holds on the recorded days, with stress, and propose it if it does." />
      </Field>
      <Fold open={attachments.pending.length > 0}>
        <ItemList as="div" className="flex flex-wrap gap-1.5" role="group" aria-label="Given to the task">
          <PendingChips pending={attachments.pending} onRemove={attachments.remove} />
        </ItemList>
      </Fold>
      {attachments.leftOut && <p role="status" className="text-xs text-muted-foreground">{attachments.leftOut}</p>}
      <div className="grid gap-3 sm:grid-cols-3">
        <Field label="Dollars at most">
          <NumberInput value={usd} onChange={setUsd} min={0.5} max={limits?.usd} step={1} precision={2} prefix="$" />
        </Field>
        <Field label="Backtests at most">
          <NumberInput value={backtests} onChange={setBacktests} min={0} max={limits?.backtests} integer />
        </Field>
        <Field label="Hours at most">
          <NumberInput value={hours} onChange={setHours} min={0.5} max={limits?.hours} step={0.5} suffix="h" />
        </Field>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1">
          <AttachMenu attached={attachments.keys} pending={attachments.pendingKeys} room={attachments.room}
            onAttach={attachments.addItem} onDetach={attachments.removeItem}
            onFiles={attachments.addFiles} disabled={!!refusal} />
          {choice && <ChoiceMenus state={state.data} choice={choice} onChoose={setChosen} />}
          <TellToggle state={state.data} tell={tell} onChange={setTell} task />
        </div>
        <Hint content={why ?? undefined} wrap={!!why}>
          <Button type="submit" size="sm" leftIcon={<FlaskConical className="size-3.5" />} disabled={!!why} pending={start.isPending}>
            Start the task
          </Button>
        </Hint>
      </div>
      <p className="text-xs text-muted-foreground">
        It works alone until it says it is done, or its dollars or hours are spent: each request within what is left, the
        month within its budget. What it proposes waits for you.
      </p>
      {start.error && (
        <Alert tone="danger" role="alert"><AlertDescription>{describe(start.error)}</AlertDescription></Alert>
      )}
    </form>
  )
}
