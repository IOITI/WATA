import { useQuery, useQueryClient } from '@tanstack/react-query'

import { useLibraryResolver } from '@/features/ta/editor/useScriptCheck'
import { prepareScript } from '@/features/ta/engine/prepare'
import { PineWorkerClient } from '@/features/ta/engine/pineWorkerClient'
import { api } from '@/lib/api'
import type { BacktestRun } from '@/lib/types'

/**
 * The titles of a run's script inputs, by their ids ("in_1": "Slow length"). A run keeps those of the inputs set apart
 * from their defaults alone: for another one that it names, a sweep's axis first, its version of the script is read
 * once in a worker. Until then, or when the script is gone or compiles no more, that title is not there.
 */
export function useInputTitles({ request }: Pick<BacktestRun, 'request'>): Record<string, string> {
  const queryClient = useQueryClient()
  const resolve = useLibraryResolver()
  const rule = request.source.kind === 'pine' ? request.source.rule : null
  const inputs = rule?.inputs ?? []
  const kept = Object.fromEntries(inputs.flatMap(({ id, title }) => (title ? [[id, title]] : [])))
  const named = [...inputs.map(({ id }) => id), ...(request.sweep?.axes ?? []).filter(({ kind }) => kind === 'input').map(({ name }) => name)]
  const { id, version } = rule?.script ?? { id: '', version: 0 }
  const titlesQuery = useQuery({
    queryKey: ['ta-input-titles', id, version],
    enabled: rule !== null && named.some((name) => !(name in kept)),
    retry: false,
    staleTime: Infinity,
    queryFn: async () => {
      const { source } = await queryClient.fetchQuery({
        queryKey: ['ta-script-version', id, version],
        queryFn: () => api.taScriptVersion(id, version),
        staleTime: Infinity,
      })
      const prepared = await prepareScript(source, resolve)
      const worker = new PineWorkerClient()
      try {
        const compiled = await worker.compile(prepared.source)
        if (!compiled.ok) throw new Error(compiled.error.message)
        return Object.fromEntries(compiled.inputs.flatMap((input) => (input.title ? [[input.id, input.title]] : [])))
      } finally {
        worker.terminate()
      }
    },
  })
  return { ...titlesQuery.data, ...kept }
}
