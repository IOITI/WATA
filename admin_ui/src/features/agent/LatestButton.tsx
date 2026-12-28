// The way back to the newest step while the agent works, once the operator scrolled up: centred over the foot of
// what scrolls, just above the field to ask the agent (which FollowEnd's own button, at the foot itself, would be under).

import { AnimatePresence } from 'framer-motion'
import { Button, motionTransitions } from 'ioiti-ui'
import { ArrowDown } from 'lucide-react'

export function LatestButton({ away, onClick }: { away: boolean; onClick: () => void }) {
  return (
    <div className="pointer-events-none absolute inset-x-0 -top-11 flex justify-center">
      <AnimatePresence>
        {away && (
          <Button size="sm" variant="outline" onClick={onClick} leftIcon={<ArrowDown aria-hidden className="size-3.5" />}
            initial={{ opacity: 0 }}
            animate={{ opacity: 1, transition: motionTransitions.easeSoft }}
            exit={{ opacity: 0, transition: motionTransitions.easeExit }}
            className="pointer-events-auto rounded-full shadow-[var(--shadow-elevated)] glass-float">
            Latest
          </Button>
        )}
      </AnimatePresence>
    </div>
  )
}
