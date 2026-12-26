import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'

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
