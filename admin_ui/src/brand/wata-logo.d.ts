import type { DetailedHTMLProps, HTMLAttributes } from 'react'

/**
 * The logo kit's `<wata-logo>` (docs/brand/wata-kit/web/wata-logo.js, copied here unedited): importing the module
 * defines the element, once. It draws its SVG in a shadow root, 220 px wide unless a class says another, its height
 * following (3:2), and plays its intro once drawn when it has the `intro` attribute.
 */
declare class WataLogoElement extends HTMLElement {
  /**
   * Plays the logo: `hover` (1.2 s, by default) or `intro` (2 s). Nothing while one plays, nor while the system asks
   * for reduced motion.
   */
  play(mode?: 'hover' | 'intro'): void
}

export default WataLogoElement

declare global {
  interface HTMLElementTagNameMap {
    'wata-logo': WataLogoElement
  }
}

declare module 'react' {
  namespace JSX {
    interface IntrinsicElements {
      'wata-logo': DetailedHTMLProps<HTMLAttributes<WataLogoElement>, WataLogoElement> & {
        /** Plays the whole animation once drawn. */
        intro?: boolean
      }
    }
  }
}
