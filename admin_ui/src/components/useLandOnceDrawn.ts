import { landOn } from 'ioiti-ui'
import { useEffect } from 'react'
import { useLocation } from 'react-router'

/**
 * Brings the part of the page an address names (`#saxo`) in sight once what stands above it is `drawn`, however long that
 * took. The shell lands on it as soon as it is there, and waits for it a few seconds only: what is read after that pushes it
 * down, out of sight in a browser that does not hold its place while a page grows (Safari).
 */
export function useLandOnceDrawn(drawn: boolean) {
  const { hash } = useLocation()
  useEffect(() => {
    if (drawn && hash) landOn(document.getElementById(decodeURIComponent(hash.slice(1))), { block: 'start' })
  }, [drawn, hash])
}
