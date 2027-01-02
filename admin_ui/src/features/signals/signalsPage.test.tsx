import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthContext } from '@/features/auth/auth-context'
import type { JournalEntry, Session, Signal } from '@/lib/types'

import { SignalsPage } from './SignalsPage'

const SESSION = { authenticated: true, timezone: 'Europe/Paris', actions_enabled: true } as Session

/** The page of a console whose configuration says this of the position a refused entry turned against, and what it holds of signals. */
function open(positionManagement: object, { signals = [], journal = [], total = journal.length }: { signals?: Signal[]; journal?: JournalEntry[]; total?: number } = {}) {
  const answers: Record<string, unknown> = {
    '/api/config': {
      config: {
        trade: {
          rules: [{ rule_type: 'allowed_indices', rule_config: { indice_ids: { us100: '1909050' } } }],
          config: { position_management: positionManagement },
        },
      },
    },
    '/api/signals': { items: signals, webhook: null },
    '/api/journal': { items: journal, total },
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

const UUID = '0f1e2d3c-4b5a-4678-9abc-def012345678'
const SIGNAL: Signal = {
  action: 'long', indice: 'us100', signal_uuid: UUID, seq: 7,
  signal_timestamp: '2026-10-13T07:30:00Z', alert_timestamp: '2026-10-13T07:31:00Z', received_timestamp: '2026-10-13T07:31:01Z',
}
const ENTRY: JournalEntry = {
  signal_uuid: UUID, action: 'long', indice: 'us100', confidence: null, signal_timestamp: SIGNAL.signal_timestamp,
  received_timestamp: SIGNAL.received_timestamp, decided_at: '2026-10-13T07:31:02Z', outcome: 'refused',
  reason: 'Max trades per day reached', position_id: null, order_id: null,
}

/** The row of the latest signal, once its journal is read. */
async function latest() {
  const table = await screen.findByRole('table', { name: 'Latest signal per index' })
  return within(table).getAllByRole('row')[1]
}

describe('the signals received', () => {
  it('says what the trader did with the latest one and why, and leads to its page', async () => {
    open({}, { signals: [SIGNAL], journal: [ENTRY] })

    const row = await latest()
    expect(await within(row).findByText('Refused')).toBeInTheDocument()
    expect(within(row).getByText('Max trades per day reached')).toBeInTheDocument()
    expect(within(row).getByRole('link')).toHaveAttribute('href', `/signals/${UUID}`)
  })

  it('leads to no page of one the trader has not decided yet: there is none', async () => {
    open({}, { signals: [SIGNAL], journal: [{ ...ENTRY, signal_uuid: '1f1e2d3c-4b5a-4678-9abc-def012345678' }] })

    const row = await latest()
    expect(await within(row).findByText('Not decided yet')).toBeInTheDocument()
    expect(within(row).queryByRole('link')).not.toBeInTheDocument()
  })

  it('has the journal of every signal before the form that sends one', async () => {
    open({}, { signals: [SIGNAL], journal: [ENTRY] })

    const journal = await screen.findByText('Signal journal')
    const form = screen.getByRole('heading', { name: 'Send a signal' })
    const funnel = screen.getByRole('heading', { name: 'Entry signals, stage by stage' })
    expect(journal.compareDocumentPosition(funnel) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(funnel.compareDocumentPosition(form) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})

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
