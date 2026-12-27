import { useQueryClient } from '@tanstack/react-query'
import { useToast } from 'ioiti-ui'
import { useCallback, useMemo, type ReactNode } from 'react'

import { useSessionRemoval } from '@/features/auth/useSessionRemoval'
import { api } from '@/lib/api'

import { PendingRemovalsContext, type RunToRemove } from './pending-removals-context'

/** How long a removal waits for its Undo. */
export const UNDO_MS = 8_000

/** Runs removed together are one removal, which one Undo brings back: its key says them all (an id has no comma). */
const keyOf = (runs: RunToRemove[]) => runs.map((run) => run.id).join(',')
const idsOf = (key: string) => key.split(',')

function removedTitle(runs: RunToRemove[]): string {
  return runs.length === 1 ? `“${runs[0].name}” removed` : `${runs.length} backtests removed`
}

/**
 * Backtests are removed without a question first: they leave the lists at once, and the server is asked to delete
 * them once the Undo has run out (or the toast is closed). A removal asked while another waits sends the one
 * waiting. Nothing is sent before: a tab closed meanwhile deletes nothing, nor does signing out. Lives in the shell,
 * so that a run removed from its own page goes on being removed on the list it leads back to. ioiti-ui's useRemoval,
 * held here for every page that lists runs, and for several runs at once.
 */
export function PendingRemovalsProvider({ children, duration = UNDO_MS }: { children: ReactNode; duration?: number }) {
  const queryClient = useQueryClient()
  const toast = useToast()

  /** Asks the server to delete them, and says what it kept. How many: every one, where it could not be asked. */
  const send = async (runs: RunToRemove[]): Promise<number> => {
    try {
      const { kept } = await api.removeBacktests(runs.map((run) => run.id))
      if (kept.length > 0) {
        const what = kept.length === 1 ? '1 backtest was kept' : `${kept.length} backtests were kept`
        toast({ title: what, description: kept[0].reason, tone: 'warning' })
      }
      return kept.length
    } catch (error: unknown) {
      toast({
        title: 'The backtests could not be removed',
        description: error instanceof Error ? error.message : String(error),
        tone: 'danger',
      })
      return runs.length
    }
  }

  const { hidden: waiting, back: returned, remove: offer, kept: forget } = useSessionRemoval<RunToRemove[]>({
    title: removedTitle,
    // Short enough for the toast's one line.
    description: 'Deleted once the bar runs out',
    duration,
    getKey: keyOf,
    onRemove: async (runs) => {
      const kept = await send(runs)
      // Shown again only once the list is read back: what was removed is then gone from it.
      await queryClient.invalidateQueries({ queryKey: ['backtests'] })
      // None was removed: they come back as an Undo brings them back.
      if (kept === runs.length) throw new Error('No backtest was removed')
    },
  })
  // What was sent is read back by the time it is done: nothing of it is left to hide.
  forget([])

  const remove = useCallback(
    (runs: RunToRemove[]) => {
      if (runs.length > 0) offer(runs)
    },
    [offer],
  )
  const hidden = useMemo(() => new Set([...waiting].flatMap(idsOf)), [waiting])
  const back = useMemo(() => new Set(returned === null ? [] : idsOf(returned)), [returned])
  const value = useMemo(() => ({ hidden, back, remove }), [hidden, back, remove])

  return <PendingRemovalsContext.Provider value={value}>{children}</PendingRemovalsContext.Provider>
}
