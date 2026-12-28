import { useQueryClient } from '@tanstack/react-query'
import { useRemoval, type Removal, type RemovalOptions } from 'ioiti-ui'

import { SESSION_KEY } from './auth-context'

/**
 * ioiti-ui's `useRemoval`, given up with the session. Its toast stays as the page changes, the sign-in page included: where
 * the operator has signed out, or the session lapsed, by the time its Undo runs out, nothing is asked of the server, and
 * what was removed is in its list at the next sign-in.
 */
export function useSessionRemoval<Item>(options: RemovalOptions<Item>): Removal<Item> {
  const queryClient = useQueryClient()
  return useRemoval<Item>({
    ...options,
    onRemove: (item) => {
      if (queryClient.getQueryData(SESSION_KEY) === null) throw new Error('Signed out')
      return options.onRemove(item)
    },
  })
}
