import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { LogServices, LogTail, Session } from '@/lib/types'
import { WithTrail } from '@/test/WithTrail'

import { LogsPage } from './LogsPage'

const SESSION: Session = {
  authenticated: true,
  version: '0.102.0',
  timezone: 'Europe/Paris',
  actions_enabled: true,
  config_edit_enabled: true,
  backtests_enabled: true,
  totp_enabled: false,
  restart_required: false,
}
const SERVICES: LogServices = {
  services: [{ id: 'wata-trader-async', name: 'Trader' }, { id: 'wata-web-server', name: 'Webhook' }],
  levels: ['INFO', 'WARNING'],
}

function tail(service: string, messages: string[]): LogTail {
  return {
    service, exists: true, modified_at: '2026-10-12T10:29:50Z',
    entries: messages.map((message, index) => ({ timestamp: `2026-10-12 12:29:0${index}`, level: 'INFO', logger: null, message })),
  }
}

/** Lets the second service answer. */
let answer: () => void

beforeEach(() => {
  const answered = new Promise<void>((resolve) => {
    answer = resolve
  })
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } })
      const { pathname } = new URL(path, 'http://admin.test')
      if (pathname === '/api/logs') return json(SERVICES)
      if (pathname === '/api/logs/wata-trader-async') return json(tail('wata-trader-async', ['First', 'Last']))
      if (pathname === '/api/logs/wata-web-server') {
        await answered
        return json(tail('wata-web-server', ['A webhook']))
      }
      throw new Error(`Unexpected request: ${path}`)
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderPage() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
        <MemoryRouter>
          <WithTrail>
            <LogsPage />
          </WithTrail>
        </MemoryRouter>
      </AuthContext.Provider>
    </QueryClientProvider>,
  )
}

/** The panel of the lines, whose name is their service's. */
const panel = async (service: string) => (await screen.findByRole('heading', { level: 2, name: service })).closest('section') as HTMLElement

describe('the logs', () => {
  it('are the lines of the service named over them, newest first, until another’s have come', async () => {
    const user = userEvent.setup()
    renderPage()

    const lines = within(await panel('Trader')).getAllByRole('listitem')
    expect(lines.map((line) => line.textContent)).toEqual([expect.stringContaining('Last'), expect.stringContaining('First')])

    await user.click(screen.getByRole('combobox', { name: 'Service' }))
    await user.click(await screen.findByRole('option', { name: /Webhook/ }))
    // Still the trader's, and said to be.
    expect(within(await panel('Trader')).getByText('Last')).toBeInTheDocument()

    answer()
    expect(await within(await panel('Webhook')).findByText('A webhook')).toBeInTheDocument()
  })

  it('are laid over the page, with all its height, and put back', async () => {
    const user = userEvent.setup()
    renderPage()
    const list = within(await panel('Trader')).getByRole('list')
    expect(list).toHaveClass('max-h-[65vh]')

    await user.click(screen.getByRole('button', { name: 'Enlarge Trader' }))
    expect(within(screen.getByRole('dialog', { name: 'Trader' })).getByRole('list')).toBe(list)
    expect(list).not.toHaveClass('max-h-[65vh]')

    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(list).toHaveClass('max-h-[65vh]')
  })
})
