// A conversation followed while the agent works: ioiti-ui's useFollowEnd keeps the view at the foot of what scrolls as
// steps and text arrive, lets go once the operator scrolls up, and leads back there ("Latest", a request just sent). What
// it does not say is where a conversation that is not under way opens: at its newest request's question.

import { useFollowEnd, type FollowEndState } from 'ioiti-ui'
import { useCallback, useLayoutEffect, useRef, type RefObject } from 'react'

import type { AgentConversation } from '@/lib/types'

import { isUnderWay } from './model'

/** The question of the newest request of a conversation of several (one alone is already in view). */
export function newestQuestion(content: HTMLElement | null): HTMLElement | null {
  const requests = content?.querySelectorAll<HTMLElement>('article[aria-label^="Request "]') ?? []
  return requests.length > 1 ? requests[requests.length - 1] : null
}

/**
 * What is followed, by a name of its own: another one starts at its foot, wherever the operator was. So the conversation
 * and the requests asked of it, not those a research task asks itself, one after the other: they pull nobody down.
 */
export function followedAs({ id, requests }: Pick<AgentConversation, 'id' | 'requests'>): string {
  return `${id}/${requests.filter((request) => request.by !== 'task').length}`
}

export function useConversationFollow(
  /** The conversation shown, once it is there. */
  conversation: AgentConversation | undefined,
  /** The page it fills, which Back gives as it was left: scrolled there already, it stays. None in a sheet. */
  page?: RefObject<HTMLElement | null> | null,
): FollowEndState {
  const live = !!conversation && isUnderWay(conversation.status)
  const { ref: followed, away, toEnd } = useFollowEnd({ of: conversation && followedAs(conversation), live })
  const content = useRef<HTMLElement>(null)
  const ref = useCallback((element: HTMLElement | null) => {
    content.current = element
    followed(element)
  }, [followed])

  // Opened once per conversation, in the frame before it is painted: after the shell's own layout effect, which opens a
  // page at its top. One under way is at its foot already.
  const opened = useRef<string>(undefined)
  const id = conversation?.id
  useLayoutEffect(() => {
    if (!id || opened.current === id) return
    opened.current = id
    let done = false
    const frame = requestAnimationFrame(() => {
      done = true
      if (!live && !page?.current?.scrollTop) newestQuestion(content.current)?.scrollIntoView?.({ block: 'start' })
    })
    return () => {
      if (done) return
      cancelAnimationFrame(frame)
      opened.current = undefined
    }
  }, [id, live, page])

  return { ref, away, toEnd }
}
