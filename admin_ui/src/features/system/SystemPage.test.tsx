import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeProvider, ToastProvider } from 'ioiti-ui'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthContext } from '@/features/auth/auth-context'
import type { Health, Session } from '@/lib/types'
import { stubPhone } from '@/test/phone'
import { service, servicesState } from '@/test/services'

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

function renderPage(at = '/system') {
  const router = createMemoryRouter([{ path: '/system', element: <SystemPage /> }], { initialEntries: [at] })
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
}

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
    renderPage('/system#saxo')
    expect(await screen.findByRole('heading', { name: /Saxo connection/ })).toBeInTheDocument()
    expect(await screen.findByText('At work')).toBeInTheDocument()
    expect(landed).toEqual([])

    await act(async () => answer())
    await waitFor(() => expect(landed).toEqual(['saxo']))
  })
})

describe('the services of the System page', () => {
  const TROUBLED: Health = {
    ...HEALTH,
    services: [
      { id: 'web_server', name: 'Web server', status: 'ok', detail: '2 signals in store' },
      { id: 'watchlist_manager', name: 'Watchlist manager', status: 'warning', detail: '1 of 2 turbos is old' },
      { id: 'rabbitmq', name: 'RabbitMQ', status: 'down', detail: 'Cannot reach it' },
      { id: 'saxo', name: 'Saxo connection', status: 'down', detail: 'Authorisation required' },
    ],
  }
  const CONTAINERS = servicesState({ services: [service('web_server', 'Web server'), service('watchlist_manager', 'Watchlist manager')] })

  function serve() {
    vi.stubGlobal('fetch', vi.fn(async (path: string) => {
      const body = path === '/api/system/health' ? TROUBLED : path === '/api/system/services' ? CONTAINERS : null
      return new Response(JSON.stringify(body ?? { detail: 'Not served here' }), { status: body ? 200 : 404, headers: { 'Content-Type': 'application/json' } })
    }))
  }

  /** The panel of the services: the containers, below, name them too. */
  const panel = async () => (await screen.findByRole('heading', { level: 2, name: 'Services' })).closest('section') as HTMLElement

  it('come with those that need a look first, each with its log and its restart', async () => {
    serve()
    const user = userEvent.setup()
    renderPage()

    const rows = within(within(await panel()).getByRole('table')).getAllByRole('row').slice(1)
    expect(rows.map((row) => within(row).getAllByRole('cell')[0].textContent)).toEqual(['RabbitMQ', 'Saxo connection', 'Watchlist manager', 'Web server'])
    const [rabbit, saxo, watchlist, web] = rows
    // Not one of WATA's containers, and no log of its own here.
    expect(within(rabbit).queryByRole('button')).not.toBeInTheDocument()
    expect(within(rabbit).queryByRole('link')).not.toBeInTheDocument()
    // No restart signs in to Saxo.
    expect(within(saxo).getByRole('link', { name: 'Authorise' })).toHaveAttribute('href', expect.stringMatching(/#saxo$/))
    expect(within(saxo).queryByRole('button')).not.toBeInTheDocument()
    expect(within(watchlist).getByRole('link', { name: 'Log of Watchlist manager' })).toHaveAttribute('href', '/logs?service=wata-watchlist-manager&level=WARNING')
    await user.click(await within(watchlist).findByRole('button', { name: 'Restart Watchlist manager' }))
    expect(await screen.findByRole('dialog', { name: 'Restart the watchlist manager' })).toHaveTextContent('What a restart of the watchlist manager costs.')
    // One that is well asks for nothing.
    expect(within(web).queryByRole('link')).not.toBeInTheDocument()
    expect(within(web).queryByRole('button')).not.toBeInTheDocument()
  })

  it('stand one under the other on a phone, whole', async () => {
    stubPhone()
    serve()
    renderPage()

    const list = await within(await panel()).findByRole('list', { name: 'Services' })
    expect(within(list).getAllByRole('listitem').map((item) => item.textContent)).toEqual([
      expect.stringContaining('RabbitMQDownCannot reach it'), expect.stringContaining('Saxo connectionDownAuthorisation required'),
      expect.stringContaining('Watchlist managerDegraded1 of 2 turbos is old'), 'Web serverUp2 signals in store',
    ])
    expect(await within(list).findByRole('button', { name: 'Restart Watchlist manager' })).toBeEnabled()
  })
})
