import type { RemovalState } from 'ioiti-ui'
import { createContext, useContext, useMemo } from 'react'

/** A run as its removal names it. */
export interface RunToRemove {
  id: string
  name: string
}

/** The runs being removed, by their id. */
export interface RunsRemoved {
  /** The runs whose removal waits for its Undo, or was sent and is not read back yet: lists leave them out. */
  hidden: ReadonlySet<string>
  /** Those of the last removal to be undone, or refused by the server: they are back in the lists. */
  back: ReadonlySet<string>
}

export interface PendingRemovals extends RunsRemoved {
  /** Hides the runs at once, and removes them once the Undo has run out. */
  remove: (runs: RunToRemove[]) => void
}

export const PendingRemovalsContext = createContext<PendingRemovals | null>(null)

const NOTHING: RunsRemoved = { hidden: new Set(), back: new Set() }

/** The runs going and those come back; none outside the shell (a page tested alone). */
export function useRunsRemoved(): RunsRemoved {
  return useContext(PendingRemovalsContext) ?? NOTHING
}

/** The runs a list leaves out. */
export function useHiddenRuns(): ReadonlySet<string> {
  return useRunsRemoved().hidden
}

/** A table of runs' `removal`: the rows close up on a run removed, and one brought back is marked (several are not). */
export function useRunRemoval(): RemovalState {
  const { hidden, back } = useRunsRemoved()
  return useMemo(() => ({ hidden, back: back.size === 1 ? [...back][0] : null }), [hidden, back])
}

export function useRemoveRuns(): (runs: RunToRemove[]) => void {
  const context = useContext(PendingRemovalsContext)
  if (!context) throw new Error('useRemoveRuns must be used inside <PendingRemovalsProvider>')
  return context.remove
}
