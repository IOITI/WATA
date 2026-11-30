import { useEffect, useState } from 'react'

/** A value once it has stood still for `ms`: what is typed asks the server when the typing pauses, not at each key. */
export function useDebounced<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(value), ms)
    return () => window.clearTimeout(timer)
  }, [value, ms])
  return settled
}
