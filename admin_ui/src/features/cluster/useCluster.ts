import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { ClusterView } from '@/lib/types'

import { isBeginning } from './clusterModel'

export const CLUSTER_EVERY = 5_000

/** The cluster as the agent of this server sees it. */
export function useCluster() {
  return useQuery({
    queryKey: ['cluster'],
    queryFn: api.cluster,
    refetchInterval: (query) => (isBeginning(query.state.data?.state) ? 2_000 : CLUSTER_EVERY),
  })
}

/** The last look that the agent answered. The dialogs go by it: one look without an answer closes none, and loses no code. */
export function useKnownView(view: ClusterView | undefined): ClusterView | null {
  const [known, setKnown] = useState<ClusterView | null>(null)
  if (view?.state && view !== known) setKnown(view)
  return view?.state ? view : known
}
