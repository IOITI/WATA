import { act } from '@testing-library/react'
import { vi } from 'vitest'

/**
 * A stand-in for a phone's window in tests: jsdom lays nothing out and has no
 * `matchMedia`, and every page is then drawn as in a wide window. Every query on
 * a width is answered as at 390 pixels, the others by no. `turn` holds the phone
 * sideways, 844 pixels wide: a wide window.
 */
export function stubPhone(): { turn: () => void } {
  let width = 390
  const heard = new Set<() => void>()
  vi.stubGlobal('matchMedia', (query: string) => {
    const edge = Number(/([\d.]+)rem/.exec(query)?.[1] ?? NaN) * 16
    return {
      // From a width up (`min-width`, `width >=`), or under it.
      get matches() {
        return /min-width|>=/.test(query) ? width >= edge : width < edge
      },
      media: query,
      addEventListener: (_: string, listener: () => void) => heard.add(listener),
      removeEventListener: (_: string, listener: () => void) => heard.delete(listener),
    }
  })
  return {
    turn: () => {
      width = 844
      act(() => heard.forEach((listener) => listener()))
    },
  }
}
