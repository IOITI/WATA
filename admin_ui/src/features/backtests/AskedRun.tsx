import { WorkState } from 'ioiti-ui'
import type { ReactNode } from 'react'

import type { BacktestRunListed } from '@/lib/types'

import { isActive } from './model'
import { StateBadge } from './parts'
import { RunPeekLink } from './RunPeek'

/**
 * A run asked for from another one's page (a stress, a model check): its state and its page, and what it found, opened
 * under them as it ends. The line stays, its badge drawing its check: nothing else of the run was shown until then.
 */
export function AskedRun({
  run,
  doneText,
  children,
}: {
  run: BacktestRunListed
  /** What a screen reader hears as it ends well. */
  doneText: string
  /** What it found, drawn once it is done: the room between the line and it is its own. */
  children: ReactNode
}) {
  const done = run.status.state === 'done'
  return (
    <div>
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <StateBadge status={run.status} />
        <RunPeekLink id={run.id} className="font-medium underline-offset-4 hover:underline">
          {run.name}
        </RunPeekLink>
      </div>
      <WorkState pending={isActive(run.status.state)} done={done} doneText={doneText} work={null}>
        {done && children}
      </WorkState>
    </div>
  )
}
