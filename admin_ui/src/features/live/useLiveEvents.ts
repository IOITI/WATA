import { useQueryClient } from '@tanstack/react-query'
import { useEventStream, useToast } from 'ioiti-ui'

import type { LiveEvent } from '@/lib/types'

import { useEventLog } from './eventLog'
import { describeEvent, eventLink, LIVE_EVENT_TYPES, staleQueries } from './liveEvents'
import { notificationsEnabled } from './notifications'

/**
 * Listen to the server's event stream while a signed-in page is open (ioiti-ui's useEventStream: each event's data
 * parsed, one that is no JSON passed over): refresh what an event made out of date, say what happened (a toast, kept
 * in the bell's log of the tab), and raise a browser notification when the tab is not the one being looked at.
 *
 * Returns whether the stream is connected. The pages keep polling either way, so what a cut missed is read again.
 */
export function useLiveEvents(): boolean {
  const queryClient = useQueryClient()
  const toast = useToast()
  const add = useEventLog()?.add

  const handle = (event: LiveEvent) => {
    for (const key of staleQueries(event)) void queryClient.invalidateQueries({ queryKey: [key] })

    const notice = describeEvent(event)
    if (!notice) return
    toast({ title: notice.title, description: notice.body, tone: notice.tone })
    add?.(notice, eventLink(event))
    if (document.visibilityState !== 'visible' && notificationsEnabled()) {
      new Notification(`WATA: ${notice.title}`, { body: notice.body, tag: event.type })
    }
  }
  const { connected } = useEventStream<Record<string, LiveEvent>>(
    '/api/events',
    Object.fromEntries(LIVE_EVENT_TYPES.map((type) => [type, handle])),
  )
  return connected
}
