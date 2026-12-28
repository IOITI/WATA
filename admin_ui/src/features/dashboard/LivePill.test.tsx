import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import { ToastProvider } from 'ioiti-ui'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { Session } from '@/lib/types'
import { openPosition, overview } from '@/test/overview'

import { LivePill } from './LivePill'

const SESSION = { authenticated: true, version: '1.0.6', timezone: 'Europe/Paris', actions_enabled: true } as Session

/** Whether the server still answers: changed by the test between two reads. */
let stopped = false

afterEach(() => vi.unstubAllGlobals())

describe('the live result in the top bar, on every page', () => {
  it('is muted and said old once the server no longer answers, until it does again', async () => {
    stopped = false
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        if (stopped) throw new TypeError('Failed to fetch')
        return new Response(JSON.stringify(overview({ open_positions: [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG')] })), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }),
    )
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
        <QueryClientProvider client={queryClient}>
          <ToastProvider>
            <MemoryRouter>
              <LivePill onClose={() => {}} />
            </MemoryRouter>
          </ToastProvider>
        </QueryClientProvider>
      </AuthContext.Provider>,
    )
    const read = () => act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
    await screen.findByText('1 open')
    expect(screen.queryByText('(stale)', { exact: false })).not.toBeInTheDocument()

    stopped = true
    await read()
    expect(await screen.findByText('(stale)', { exact: false })).toBeInTheDocument()

    stopped = false
    await read()
    await vi.waitFor(() => expect(screen.queryByText('(stale)', { exact: false })).not.toBeInTheDocument())
  })
})
