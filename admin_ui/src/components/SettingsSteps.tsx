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
  const shown = reviewing ? 'review' : 'settings'
  // Each step by its own name: gone back to before it has left, it is the one that was there, not a new one, and a ref
  // they shared stayed on the other.
  const steps = useRef(new Map<string, HTMLDivElement>())
  const was = useRef(shown)
  useLayoutEffect(() => {
    if (was.current === shown) return
    was.current = shown
    steps.current.get(shown)?.focus({ preventScroll: true })
  }, [shown])

  const stands = (element: HTMLDivElement) => {
    const held = steps.current
    held.set(shown, element)
    return () => {
      if (held.get(shown) === element) held.delete(shown)
    }
  }

  return (
    <Views value={shown} order={STEPS}>
      <div ref={stands} tabIndex={-1} className="outline-none">
        {reviewing ? review : settings}
      </div>
    </Views>
  )
}
