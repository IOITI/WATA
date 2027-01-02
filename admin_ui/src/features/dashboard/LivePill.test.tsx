import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { Session } from '@/lib/types'
import { exits } from '@/test/exits'
import { openPosition, overview } from '@/test/overview'

import { LivePill } from './LivePill'

const SESSION = { authenticated: true, version: '1.0.6', timezone: 'Europe/Paris', actions_enabled: true } as Session

/** Whether the server still answers, and when the position monitor last saw a price: changed by the test between two reads. */
let stopped = false
let observedAt: string | null = null

afterEach(() => vi.unstubAllGlobals())

function renderPill() {
  stopped = false
  observedAt = null
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => {
      if (stopped) throw new TypeError('Failed to fetch')
      const held = openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: exits(), live_observed_at: observedAt ?? new Date().toISOString() })
      return new Response(JSON.stringify(overview({ open_positions: [held] })), { status: 200, headers: { 'Content-Type': 'application/json' } })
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
  return () => act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
}

describe('the live result in the top bar, on every page', () => {
  it('is muted and said old once the server no longer answers, until it does again', async () => {
    const read = renderPill()
    await screen.findByText('1 open')
    expect(screen.queryByText('(stale)', { exact: false })).not.toBeInTheDocument()

    stopped = true
    await read()
    expect(await screen.findByText('(stale)', { exact: false })).toBeInTheDocument()

    stopped = false
    await read()
    await vi.waitFor(() => expect(screen.queryByText('(stale)', { exact: false })).not.toBeInTheDocument())
  })

  it('is muted too while the server answers and the position monitor has said nothing for a minute', async () => {
    const read = renderPill()
    await screen.findByText('1 open')

    observedAt = new Date(Date.now() - 90_000).toISOString()
    await read()
    expect(await screen.findByText('(stale)', { exact: false })).toBeInTheDocument()
  })

  it('says where each position is sold once opened, and not by an answer from before', async () => {
    const user = userEvent.setup()
    const read = renderPill()
    await user.click(await screen.findByRole('button', { name: /1 open/ }))
    expect(await screen.findByText('Sold at −15.00% or +1.50%')).toBeInTheDocument()

    stopped = true
    await read()
    expect(await screen.findByText('The server does not answer: this is from before.')).toBeInTheDocument()
    expect(screen.queryByText(/^Sold at/)).not.toBeInTheDocument()
  })
})
