import { param } from 'ioiti-ui'
import { useAddressParam } from 'ioiti-ui/react-router'
import { useEffect, useRef, useState } from 'react'

const TEXT = param.text()
/** The search is asked, and written in the address, once the typing pauses. */
const PAUSE_MS = 250

/**
 * A page's search, kept in its address under *name*: what is typed, how it is typed, and what is asked once the typing
 * pauses. The address may change by itself too: Back, a link.
 */
export function useAddressSearch(name = 'q'): [typed: string, type: (words: string) => void, asked: string] {
  const [asked, ask] = useAddressParam(name, TEXT)
  const [typed, type] = useState(asked)
  const written = useRef(asked)
  useEffect(() => {
    if (asked === written.current) return
    written.current = asked
    type(asked)
  }, [asked])
  useEffect(() => {
    if (typed === written.current) return
    const timer = window.setTimeout(() => {
      written.current = typed
      ask(typed)
    }, PAUSE_MS)
    return () => window.clearTimeout(timer)
  }, [typed, ask])
  return [typed, type, asked.trim()]
}
