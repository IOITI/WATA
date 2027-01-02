import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'

/** How often the journal is read again: what QueryState counts the answers by. */
export const JOURNAL_EVERY_MS = 15_000

/** The trader's journal, its latest decisions: one reading for all that shows it on a page. */
export function useJournal() {
  return useQuery({ queryKey: ['journal'], queryFn: () => api.journal(), refetchInterval: JOURNAL_EVERY_MS })
}
