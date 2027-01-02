import { useQuery } from '@tanstack/react-query'
import { cn, StatusIsland, SignedValue, toneOf, useFreshness, useNow, TextLink } from 'ioiti-ui'
import type { StatusIslandState } from 'ioiti-ui'
import { useState, type ReactNode } from 'react'

import { ActionBadge } from '@/components/status'
import { useSession } from '@/features/auth/auth-context'
import { CloseButton } from '@/features/positions/ClosePositionButton'
import { soldAtLine } from '@/features/positions/exits'
import { PositionLiveValue } from '@/features/positions/PositionLiveValue'
import { isValueOld, unrealisedProfitLoss } from '@/features/positions/unrealised'
import { api } from '@/lib/api'
import type { Position } from '@/lib/types'

import { entryBlockers } from './entryState'
import { overviewEvery } from './overviewEvery'

const DOT = {
  positive: 'bg-positive',
  negative: 'bg-negative',
  warning: 'bg-warning',
  neutral: 'bg-chart-muted',
}

function Dot({ tone }: { tone: keyof typeof DOT }) {
  return <span aria-hidden className={cn('size-2 shrink-0 rounded-full', DOT[tone])} />
}

/**
 * On every page, in the top bar: the open positions' live result, or whether a new entry would be taken. Opened,
 * the positions with their Close, and what holds the next entry back. Reads the shell's overview, which is read
 * every few seconds while a position is open: its figure is muted once the server's answers stop, as the page's are,
 * and that there is none, or that an entry would be taken, is no longer said. The shell tells sooner (`silent`), and
 * confirms its Close (`onClose`): a phone turned has another pill, in the other bar.
 */
export function LivePill({ silent = false, onClose }: { silent?: boolean; onClose: (position: Position) => void }) {
  const { actions_enabled: actionsEnabled, timezone } = useSession()
  const [state, setState] = useState<StatusIslandState>('collapsed')
  const expanded = state === 'expanded'
  // What depends on the time: an entry window opening or closing.
  const now = useNow(expanded ? 1_000 : 15_000)
  const overviewQuery = useQuery({ queryKey: ['overview'], queryFn: api.overview })
  const overview = overviewQuery.data
  const stale = useFreshness({ query: overviewQuery, every: overviewEvery(overview) })?.stale || silent
  if (!overview) return null

  const positions = overview.open_positions ?? []
  const blockers = entryBlockers(overview, now)
  const paused = overview.entries_paused_since !== null

  let compact: ReactNode
  let quiet = false
  if (positions.length > 0) {
    // One figure: in euros when each position's is known, else the one position's percent.
    const unrealised = positions.map(unrealisedProfitLoss)
    const total = unrealised.every((value) => value !== null) ? unrealised.reduce<number>((sum, value) => sum + (value ?? 0), 0) : null
    const single = positions.length === 1 ? (positions[0].live_performance_percent ?? null) : null
    // The server answers, and the position monitor may say nothing any more of what it gives.
    const old = stale || positions.some((position) => isValueOld(position, now))
    compact = (
      <>
        <Dot tone={old ? 'neutral' : toneOf(total ?? single)} />
        <span className="hidden sm:inline">{positions.length} open</span>
        {total !== null ? (
          <SignedValue value={total} kind="money" stale={old} animate />
        ) : (
          single !== null && <SignedValue value={single} kind="percent" stale={old} animate />
        )}
      </>
    )
  } else if (stale) {
    compact = (
      <>
        <Dot tone="warning" />
        <span className="hidden sm:inline">Positions not known</span>
        <span className="sm:hidden">Not known</span>
      </>
    )
  } else if (paused) {
    compact = (
      <>
        <Dot tone="warning" />
        <span>Entries paused</span>
      </>
    )
  } else if (blockers.length > 0) {
    compact = (
      <>
        <Dot tone="neutral" />
        <span className="hidden sm:inline">Entries blocked</span>
        <span className="sm:hidden">Blocked</span>
      </>
    )
  } else {
    quiet = true
    compact = (
      <>
        <Dot tone="neutral" />
        <span className="text-muted-foreground">No position</span>
      </>
    )
  }

  return (
    <StatusIsland
      label="Live trading"
      state={state}
      onStateChange={setState}
      compact={compact}
      // Nothing to say on a phone, whose bar has no room to spare.
      className={quiet ? 'hidden shrink-0 sm:inline-flex' : 'shrink-0'}
    >
      {/* Clear of the island's close button, which a phone's bar has at its foot. */}
      <div className="space-y-3 text-xs md:pr-7">
        <p className="text-sm font-semibold">
          {positions.length === 0 ? (stale ? 'Positions not known' : 'No open position') : `${positions.length} open position${positions.length === 1 ? '' : 's'}`}
        </p>
        {stale && <p className="text-warning">The server does not answer: this is from before.</p>}
        {positions.map((position) => (
          <div key={position.position_id} className="space-y-1.5">
            <div className="flex items-start justify-between gap-2">
              <p className="min-w-0 truncate font-medium">{position.instrument_name ?? `Position ${position.position_id}`}</p>
              <ActionBadge action={position.action} />
            </div>
            <div className="flex items-end justify-between gap-2">
              <PositionLiveValue position={position} timeZone={timezone} align="start" />
              {actionsEnabled && <CloseButton onClick={() => onClose(position)} />}
            </div>
            {!stale && position.exits && <p className="text-muted-foreground">{soldAtLine(position.exits)}</p>}
          </div>
        ))}
        <div className="space-y-1 border-t border-border/60 pt-2">
          <p className="font-medium">
            Next entry:{' '}
            {stale ? (
              <span className="text-warning">not known</span>
            ) : blockers.length > 0 ? (
              <span className="text-warning">blocked</span>
            ) : (
              <span className="text-positive">open</span>
            )}
          </p>
          {!stale && blockers.length > 0 && (
            <ul className="space-y-0.5 text-muted-foreground">
              {blockers.map((blocker) => (
                <li key={blocker.code}>{blocker.reason}</li>
              ))}
            </ul>
          )}
        </div>
        <TextLink href="/" onClick={() => setState('collapsed')} className="inline-block">
          {paused ? 'Resume entries on the dashboard' : 'The dashboard'}
        </TextLink>
      </div>
    </StatusIsland>
  )
}
