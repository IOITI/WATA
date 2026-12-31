// One answer of GET /api/docs for the documentation's own page, the top bar's button, the palette and what the AI agent is
// given: it changes with a release alone.

import { api } from '@/lib/api'

export const DOCS_QUERY = { queryKey: ['docs'], queryFn: api.docs, staleTime: Infinity } as const
