// A research task Claude works on from outside WATA, handed to the AI agent by the operator: the dollars it may spend
// from now, the model and the effort it goes on with. Claude never asks for this, nor spends any of them. The agent's
// next request is told what Claude noted and ran; the task's backtests and deadline stay what they are.

import { Alert, AlertDescription, Button, Dialog, Field, formatDuration, NumberInput, useDescribeError, useNow } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { AgentChoice, AgentConversation, AgentTask } from '@/lib/types'

import { ChoiceMenus } from './ChoiceMenus'
import { dollarsOffered, leftOf } from './claudeWork'
import { askRefusal, choiceOf, writersOf } from './model'
import { conversationKey, useAgentState } from './useConversation'

export function HandOverDialog({ conversation, task, open, onClose }: {
  conversation: AgentConversation
  task: AgentTask
  open: boolean
  onClose: () => void
}) {
  const describe = useDescribeError()
  const state = useAgentState()
  const now = useNow(30_000)
  const most = state.data?.tasks?.usd
  const [usd, setUsd] = useState<number | null>(() => dollarsOffered(task, most))
  const [chosen, setChosen] = useState<AgentChoice | null>(null)
  const choice = chosen ?? choiceOf(state.data, conversation)
  const hand = useAction({
    mutationFn: () => api.handTaskToAgent(conversation.id, { usd: usd ?? 0, model: choice?.model, effort: choice?.effort }),
    invalidates: [conversationKey(conversation.id), ['agent'], ['agent-conversations']],
    failure: 'inline',
    onSuccess: onClose,
  })
  const left = leftOf(task, now)
  const why = askRefusal(state.data) ?? (usd === null ? 'Say how many dollars it may spend' : null)

  return (
    <Dialog
      open={open}
      onClose={hand.isPending ? () => {} : onClose}
      title="Let the AI agent go on"
      description="Its next request is told what Claude noted and ran. It then works alone until it says it is done, or its dollars or hours are spent."
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={hand.isPending}>Cancel</Button>
          <Button size="sm" disabled={!!why} pending={hand.isPending} onClick={() => hand.mutate()}>Let it go on</Button>
        </>
      }
    >
      <form className="space-y-3" onSubmit={(event) => { event.preventDefault(); if (!why) hand.mutate() }}>
        <Field label="Dollars it may spend">
          <NumberInput value={usd} onChange={setUsd} min={0.5} max={most} step={1} precision={2} prefix="$" />
        </Field>
        {choice && (
          <div className="flex flex-wrap items-center gap-1">
            <ChoiceMenus state={state.data} choice={choice} onChoose={setChosen} writers={writersOf(conversation)} />
          </div>
        )}
        <p className="text-xs text-muted-foreground">
          Left of the task: {left.backtests} {left.backtests === 1 ? 'backtest' : 'backtests'} and{' '}
          {formatDuration(left.milliseconds)}. Claude stops working on it, unless it takes it again.
        </p>
        {why && state.data && <p role="status" className="text-xs text-muted-foreground">{why}</p>}
        {hand.error && (
          <Alert tone="danger" role="alert"><AlertDescription>{describe(hand.error)}</AlertDescription></Alert>
        )}
      </form>
    </Dialog>
  )
}
