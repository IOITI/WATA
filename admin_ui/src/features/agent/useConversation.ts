// A conversation of the AI agent as a page follows it: read whole, then kept up to date by its stream
// (/api/agent/conversations/<id>/stream): "changed" reads it again, "delta" adds a piece of text where it
// belongs, "writing" says a tool call's input growing. The admin works on it whether a page follows or not.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEventStream } from 'ioiti-ui'
import { useEffect, useRef } from 'react'

import { api } from '@/lib/api'
import type { AgentConversation } from '@/lib/types'

import { foldDelta, foldWriting } from './model'
import type { Delta } from './model'

// Several steps in a row (a tool's start and end): read once.
const REFRESH_AFTER_MS = 150

export function conversationKey(id: string | null) {
  return ['agent-conversation', id] as const
}

export function useConversation(id: string | null) {
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: conversationKey(id),
    queryFn: () => api.agentConversation(id!),
    enabled: !!id,
  })

  // Several steps in a row are read once: the read waiting, if any, for this conversation.
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(
    () => () => {
      if (timer.current !== undefined) clearTimeout(timer.current)
      timer.current = undefined
    },
    [id],
  )
  const key = conversationKey(id)
  const refresh = () => {
    if (timer.current !== undefined) return
    timer.current = setTimeout(() => {
      timer.current = undefined
      void queryClient.invalidateQueries({ queryKey: key })
    }, REFRESH_AFTER_MS)
  }

  // ioiti-ui's useEventStream: each event's data parsed (one that is no JSON passed over), closed when the page goes.
  useEventStream<{ connected: unknown; changed: unknown; delta: Delta; writing: { request: number; tool: string; chars: number } }>(
    id ? `/api/agent/conversations/${encodeURIComponent(id)}/stream` : null,
    {
      // Connected, again after a cut too: what was missed is read whole.
      connected: refresh,
      changed: refresh,
      delta: (delta) => {
        let stale = false
        queryClient.setQueryData<AgentConversation>(key, (current) => {
          if (!current) return current
          const folded = foldDelta(current.pending, delta)
          stale = folded.stale
          return { ...current, pending: folded.pending }
        })
        if (stale) refresh()
      },
      writing: (writing) =>
        queryClient.setQueryData<AgentConversation>(key, (current) =>
          current ? { ...current, pending: foldWriting(current.pending, writing.request, writing.tool, writing.chars) } : current),
    },
  )

  return query
}

/** How often the shell reads the agent's state again, on every page, in milliseconds. */
export const AGENT_EVERY_MS = 60_000

/** Whether the agent is on, its key set, its month's spending and its limits. */
export function useAgentState() {
  return useQuery({ queryKey: ['agent'], queryFn: api.agent, staleTime: 10_000 })
}

/** What the agent last concluded on these things (run:<id>, rule:<id>, day:<date>, position:<id>), while it is on. */
export function useVerdicts(about: string[]) {
  const state = useAgentState()
  return useQuery({
    queryKey: ['agent-verdicts', about],
    queryFn: () => api.agentVerdicts(about),
    enabled: !!state.data?.enabled && about.length > 0,
    staleTime: 30_000,
  })
}

