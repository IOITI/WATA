import { Button } from 'ioiti-ui'
import { useState } from 'react'

import type { Position } from '@/lib/types'

import { ClosePositionDialog } from './ClosePositionDialog'

/** Asks to sell one open position: the button alone, its confirmation held by whoever draws it. */
export function CloseButton({ onClick }: { onClick: () => void }) {
  return (
    // It sells at market: it must not look like the neutral buttons around it.
    <Button variant="danger" size="sm" onClick={onClick}>
      Close
    </Button>
  )
}

/** Ask the position monitor to sell one open position. */
export function ClosePositionButton({ position }: { position: Position }) {
  const [confirming, setConfirming] = useState(false)

  return (
    <>
      <CloseButton onClick={() => setConfirming(true)} />
      <ClosePositionDialog position={position} open={confirming} onClose={() => setConfirming(false)} />
    </>
  )
}
