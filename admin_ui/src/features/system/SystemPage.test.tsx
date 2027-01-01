import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import { ThemeProvider, ToastProvider } from 'ioiti-ui'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthContext } from '@/features/auth/auth-context'
import type { Health, Session } from '@/lib/types'

import { SystemPage } from './SystemPage'

const SESSION: Session = {
  authenticated: true, version: '1.10.1', timezone: 'Europe/Paris', actions_enabled: true, config_edit_enabled: true,
  backtests_enabled: true, totp_enabled: false, restart_required: false,
}
const HEALTH: Health = {
  version: '1.10.1', checked_at: '2026-12-17T15:42:00Z', status: 'ok', queues: [], watchlist: null, config_modified_at: '',
  services: [{ id: 'trader', name: 'Trader', status: 'ok', detail: 'At work' }],
}

const scrolling = Element.prototype.scrollIntoView
afterEach(() => {
  Element.prototype.scrollIntoView = scrolling
  vi.unstubAllGlobals()
})

describe('the System page, opened on a part of it', () => {
  it('brings that part back in sight once the panels above it are drawn', async () => {
    const landed: string[] = []
    Element.prototype.scrollIntoView = function (this: Element) {
      landed.push(this.id)
    }
    // The release and the containers answer late: until then, their panels are as high as a wait.
    let answer = () => {}
    const late = new Promise<void>((resolve) => {
      answer = resolve
    })
    vi.stubGlobal('fetch', vi.fn(async (path: string) => {
      if (path === '/api/system/health') return new Response(JSON.stringify(HEALTH), { status: 200, headers: { 'Content-Type': 'application/json' } })
      if (path === '/api/system/release' || path === '/api/system/services') await late
      return new Response(JSON.stringify({ detail: 'Not served here' }), { status: 404, headers: { 'Content-Type': 'application/json' } })
    }))
    const router = createMemoryRouter([{ path: '/system', element: <SystemPage /> }], { initialEntries: ['/system#saxo'] })
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ThemeProvider>
          <ToastProvider>
            <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
              <RouterProvider router={router} />
            </AuthContext.Provider>
          </ToastProvider>
        </ThemeProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('heading', { name: /Saxo connection/ })).toBeInTheDocument()
    expect(await screen.findByText('At work')).toBeInTheDocument()
    expect(landed).toEqual([])

    await act(async () => answer())
    await waitFor(() => expect(landed).toEqual(['saxo']))
  })
})
