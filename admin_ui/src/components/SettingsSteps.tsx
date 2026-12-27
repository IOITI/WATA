import { Views } from 'ioiti-ui'
import { useLayoutEffect, useRef } from 'react'
import type { ReactNode } from 'react'

const STEPS = ['settings', 'review']

interface SettingsStepsProps {
  reviewing: boolean
  settings: ReactNode
  review: ReactNode
}

/**
 * The two steps of a settings dialog: the settings, then the review of what
 * saving them changes. Each comes from its side of the other, and takes the
 * focus: the button that led to it has gone with its own step.
 */
export function SettingsSteps({ reviewing, settings, review }: SettingsStepsProps) {
  const step = useRef<HTMLDivElement>(null)
  const was = useRef(reviewing)
  useLayoutEffect(() => {
    if (was.current === reviewing) return
    was.current = reviewing
    step.current?.focus({ preventScroll: true })
  }, [reviewing])

  return (
    <Views value={reviewing ? 'review' : 'settings'} order={STEPS}>
      <div ref={step} tabIndex={-1} className="outline-none">
        {reviewing ? review : settings}
      </div>
    </Views>
  )
}
