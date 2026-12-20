import '@/brand/wata-logo.js'

import type WataLogoElement from '@/brand/wata-logo.js'
import { cn } from 'ioiti-ui'
import { useImperativeHandle, useRef } from 'react'
import type { Ref } from 'react'

/** What a page asks of the logo: to play it, as a hover does. */
export interface WataLogoHandle {
  play: (mode?: 'hover' | 'intro') => void
}

/** The props of `WataLogo`. */
interface WataLogoProps {
  /** Plays the whole animation (2 s) once drawn: the sign-in page's. */
  intro?: boolean
  /** Its width, its height following (3:2): `w-40`. */
  className?: string
  ref?: Ref<WataLogoHandle>
}

/**
 * WATA's logo, the kit's `<wata-logo>`, for the eye alone: what holds it says the name (a link, a heading). It plays
 * on hover, on `play()`, and not at all when the system asks for reduced motion. The element takes no pointer, so that
 * the title of its SVG never shows as a tooltip: its box plays it, as the element would have.
 */
export function WataLogo({ intro = false, className, ref }: WataLogoProps) {
  const logo = useRef<WataLogoElement>(null)
  useImperativeHandle(ref, () => ({ play: (mode = 'hover') => logo.current?.play(mode) }), [])
  return (
    <span className={cn('inline-flex shrink-0', className)} onPointerEnter={() => logo.current?.play('hover')}>
      <wata-logo ref={logo} intro={intro || undefined} aria-hidden="true" className="pointer-events-none w-full" />
    </span>
  )
}
