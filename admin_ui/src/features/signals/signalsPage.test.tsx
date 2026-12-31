import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthContext } from '@/features/auth/auth-context'
import type { Session } from '@/lib/types'

import { SignalsPage } from './SignalsPage'

const SESSION = { authenticated: true, timezone: 'Europe/Paris', actions_enabled: true } as Session

/** The page of a console whose configuration says this of the position a refused entry turned against. */
function open(positionManagement: object) {
  const answers: Record<string, unknown> = {
    '/api/config': {
      config: {
        trade: {
          rules: [{ rule_type: 'allowed_indices', rule_config: { indice_ids: { us100: '1909050' } } }],
          config: { position_management: positionManagement },
        },
      },
    },
    '/api/signals': { items: [], webhook: null },
    '/api/journal': { items: [], total: 0 },
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      const answer = answers[path.split('?')[0]]
      if (!answer) throw new Error(`Unexpected request: ${path}`)
      return new Response(JSON.stringify(answer), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AuthContext value={{ session: SESSION, error: null, login: vi.fn(), logout: vi.fn() }}>
        <ToastProvider>
          <MemoryRouter>
            <SignalsPage />
          </MemoryRouter>
        </ToastProvider>
      </AuthContext>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('a signal sent by hand', () => {
  it.each([
    [{}, 'If one refuses the signal, nothing is opened, but a position held the other way is still closed, unless it is the signal’s confidence that is too low.'],
    [{ close_on_refused_entry: false }, 'If one refuses the signal, nothing is opened or closed.'],
  ])('says what becomes of the position held the other way when it is refused, with %j', async (positionManagement, said) => {
    open(positionManagement)
    const user = userEvent.setup()

    await user.click(await screen.findByRole('combobox', { name: 'Signal' }))
    await user.click(await screen.findByRole('option', { name: /Open long/ }))
    await user.click(await screen.findByRole('button', { name: 'Review and send' }))

    const dialog = await screen.findByRole('dialog', { name: /^Send “/ })
    expect(within(dialog).getByText(/exactly as for a strategy’s signal/)).toHaveTextContent(said)
  })
})
