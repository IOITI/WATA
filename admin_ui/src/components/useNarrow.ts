import { useSyncExternalStore } from 'react'

/** A phone's width: under it, ioiti-ui's data tables draw their rows as cards. */
const NARROW = '(width < 40rem)'

function listen(changed: () => void): () => void {
  const query = window.matchMedia?.(NARROW)
  query?.addEventListener('change', changed)
  return () => query?.removeEventListener('change', changed)
}

/** Whether the window is a phone's: for what is laid out another way there, drawn once and not twice with one of them hidden. */
export function useNarrow(): boolean {
  return useSyncExternalStore(listen, () => window.matchMedia?.(NARROW).matches ?? false)
}
