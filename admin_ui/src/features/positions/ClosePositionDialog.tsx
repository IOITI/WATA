// The confirmation of a close of one position: the Positions page's, and the AI agent's proposal of the same (its
// card), sent with the proposal it applies so that the audit trail says so. Once asked, the close is followed to
// its outcome by the shell's card (FollowProvider), or said in a toast. New entries can be paused with it, so that the
// next signal does not buy again what was just sold by hand.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Checkbox, formatNumber, useToast } from 'ioiti-ui'
import { useState } from 'react'

import { ConfirmLiveAction } from '@/components/ConfirmLiveAction'
import { useFollow } from '@/features/live/follow-context'
import { api } from '@/lib/api'
import type { Position } from '@/lib/types'

export function ClosePositionDialog({ position, open, onClose, proposal, onDone, onRefused }: {
  position: Pick<Position, 'position_id' | 'instrument_name'> & { position_amount?: number | null }
  open: boolean
  onClose: () => void
  /** The AI agent's proposal this applies (<conversation>/<proposal>). */
  proposal?: string
  onDone?: () => void
  /** What the server answered when it refused it. */
  onRefused?: (message: string) => void
}) {
  const toast = useToast()
  const follow = useFollow()
  const queryClient = useQueryClient()
  const [pausing, setPausing] = useState(false)
  // The shell reads it on every page: whether entries are paused already. Asked here only while the question is.
  const overviewQuery = useQuery({ queryKey: ['overview'], queryFn: api.overview, enabled: open })
  const paused = (overviewQuery.data?.entries_paused_since ?? null) !== null
  const pause = useMutation({
    mutationFn: () => api.pauseEntries(),
    onSuccess: () =>
      toast({ title: 'New entries paused', description: 'The trader refuses signals that would open a position, until you resume them.', tone: 'success' }),
    // Said apart from the close, which went before it and has its own answer.
    onError: (error) =>
      toast({ title: 'New entries are not paused', description: error.message, tone: 'danger', action: { label: 'The dashboard', href: '/' } }),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['overview'] }),
  })
  const mutation = useMutation({
    // When it was asked, by this browser's clock: the card that follows it takes the sells sent from then on.
    mutationFn: (_askedAt: number) => api.closePosition(position.position_id, proposal),
    onSuccess: (_closing, askedAt) => {
      setPausing(false)
      onClose()
      onDone?.()
      if (follow) {
        follow({
          kind: 'close',
          positionId: position.position_id,
          instrument: position.instrument_name,
          amount: position.position_amount ?? null,
          askedAt,
        })
      } else {
        toast({
          title: 'Close requested',
          description: 'The position monitor sells it now; the result shows here and on Telegram.',
          tone: 'success',
        })
      }
      void queryClient.invalidateQueries({ queryKey: ['overview'] })
      void queryClient.invalidateQueries({ queryKey: ['positions'] })
    },
    onError: (error) => onRefused?.(error.message),
  })
  const what = position.instrument_name ?? position.position_id

  return (
    <ConfirmLiveAction
      open={open}
      title="Close this position"
      confirmLabel="Slide to close"
      doneLabel="Requested"
      pending={mutation.isPending}
      error={mutation.error?.message}
      onConfirm={() => {
        // The sale leaves first and waits for nothing: neither for the pause to be asked, nor for its answer.
        mutation.mutate(Date.now())
        if (pausing && !paused) pause.mutate()
      }}
      onClose={() => {
        mutation.reset()
        setPausing(false)
        onClose()
      }}
      description={
        <>
          The position monitor will sell{' '}
          <strong>
            {position.position_amount != null ? `${formatNumber(position.position_amount)} × ${what}` : what}
          </strong>{' '}
          at market. Other positions are not touched. The request is dropped if the monitor has not taken it within
          a minute.
          {paused ? (
            <p className="mt-3">New entries are paused: no signal buys again after it.</p>
          ) : (
            <div className="mt-3">
              <Checkbox
                label="Also pause new entries"
                description="So that the next signal does not buy again. Until you resume them, on the dashboard."
                checked={pausing}
                onChange={(event) => setPausing(event.target.checked)}
              />
            </div>
          )}
        </>
      }
    />
  )
}
