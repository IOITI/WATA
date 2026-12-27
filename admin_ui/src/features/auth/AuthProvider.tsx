import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo } from 'react'
import type { ReactNode } from 'react'

import { api, ApiError, setUnauthorizedListener } from '@/lib/api'
import { forgetRemembered } from '@/lib/remembered'
import type { Session } from '@/lib/types'

import { AuthContext } from './auth-context'
import type { AuthState } from './auth-context'
import { wishesToSignOut, wishToSignOut } from './signOutWish'

const SESSION_KEY = ['session'] as const

const isOver = (error: unknown) => error instanceof ApiError && error.status === 401

/** Ends the session on the server. One that does not answer has it ended before a session is believed again. */
async function signOut(): Promise<void> {
  wishToSignOut(true)
  try {
    await api.logout()
  } catch (error) {
    if (!isOver(error)) return
  }
  wishToSignOut(false)
}

async function readSession(): Promise<Session | null> {
  if (wishesToSignOut()) {
    await signOut()
    return null
  }
  try {
    return await api.session()
  } catch (error) {
    if (isOver(error)) return null
    throw error
  }
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient()

  const sessionQuery = useQuery({
    queryKey: SESSION_KEY,
    queryFn: readSession,
    // Also picks up "restart required" after a config save, and a session that expired.
    refetchInterval: 60_000,
    staleTime: 10_000,
  })

  const signOutLocally = useCallback(() => {
    queryClient.setQueryData(SESSION_KEY, null)
    // Nothing fetched under the old session may be shown to whoever signs in next.
    queryClient.removeQueries({ predicate: (query) => query.queryKey[0] !== SESSION_KEY[0] })
  }, [queryClient])

  useEffect(() => {
    setUnauthorizedListener(signOutLocally)
    return () => setUnauthorizedListener(null)
  }, [signOutLocally])

  const login = useCallback(
    async (password: string, code?: string) => {
      await api.login(password, code)
      wishToSignOut(false) // of the session before
      await queryClient.invalidateQueries({ queryKey: SESSION_KEY })
    },
    [queryClient],
  )

  const logout = useCallback(async () => {
    await signOut()
    // Signed out on purpose: the palettes forget the entries chosen last (a lapsed session keeps them).
    forgetRemembered()
    signOutLocally()
  }, [signOutLocally])

  const value = useMemo<AuthState>(
    () => ({
      session: sessionQuery.isPending ? undefined : (sessionQuery.data ?? null),
      // Only where there is nothing else to show. A session that is known stays as it was while the server cannot be asked
      // about it: the pages say themselves that their answers stopped, and keep what is being typed in them. The server
      // still judges every request: a session it no longer knows is signed out at the first 401.
      error: sessionQuery.isError && !sessionQuery.data ? sessionQuery.error.message : null,
      login,
      logout,
    }),
    [sessionQuery.isPending, sessionQuery.data, sessionQuery.isError, sessionQuery.error, login, logout],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
