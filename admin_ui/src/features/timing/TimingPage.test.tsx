import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'

import type { ExecutionTimings, TimingEntry } from '@/lib/types'
import { getPart } from '@/test/parts'
import { readIn2026 } from '@/test/readIn2026'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { TimingPage } from './TimingPage'

readIn2026()

const purchase = (timestamp: string, order: number, saved: number | null = order + 400): TimingEntry => ({
  timestamp, action: 'long', confidence: null, position_scale: 1, total_ms: saved ?? order,
  steps: {
    scale_calculated: 2, turbo_found: 102, spending_power_fetched: 112, amount_calculated: 113, order_placed: order,
    ...(saved === null ? {} : { position_confirmed: saved - 20, db_persisted: saved }),
  },
})

function open(entries: TimingEntry[]) {
  const answer: ExecutionTimings = {
    steps: [], entries, summary: { trade_count: entries.length, median_total_ms: null, p90_total_ms: null, slowest_total_ms: null },
  }
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    if (!path.startsWith('/api/execution-timing')) throw new Error(`Unexpected request: ${path}`)
    return new Response(JSON.stringify(answer), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }))
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/timing']}>
        <SignedIn>
          <WithTrail>
            <TimingPage />
          </WithTrail>
        </SignedIn>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('the Execution timing page', () => {
  it('says first what each step of the typical purchase takes, those that set the price apart', async () => {
    open([purchase('2026-12-16 15:12:00', 313), purchase('2026-12-15 10:05:30', 413), purchase('2026-12-14 09:31:10', 1113)])

    const before = within(await screen.findByRole('list', { name: 'Until Saxo has the order' })).getAllByRole('listitem')
    expect(before.map((row) => row.textContent)).toEqual([
      'Working out how much to use2 ms',
      'Choosing the turbo100 ms',
      'Then waiting for the balance10 ms',
      'Counting the turbos to buy1 ms',
      'Saxo taking the order300 ms',
    ])
    expect(within(screen.getByRole('list', { name: 'Once Saxo has the order' })).getAllByRole('listitem')).toHaveLength(2)
    expect(screen.getAllByRole('heading', { level: 2 })[0]).toHaveTextContent('The typical purchase')
  })

  it('leads from the slowest, and from each purchase, to the orders of its day', async () => {
    open([purchase('2026-12-16 15:12:00', 313), purchase('2026-12-14 09:31:10', 1113, null)])

    const table = await screen.findByRole('table', { name: 'What each step of each purchase took, in milliseconds' })
    const [, first, second] = within(table).getAllByRole('row')
    expect(within(first).getByRole('link')).toHaveAttribute('href', '/orders?period=2026-12-16..2026-12-16')
    // A purchase never confirmed: its steps after the order are not known.
    expect(within(second).getAllByRole('cell').map((cell) => cell.textContent).slice(1)).toEqual(['1,113 ms', 'Long', '2', '100', '10', '1', '1,000', '—', '—'])
    // Its row, and the tile of the slowest.
    expect(screen.getAllByRole('link').filter((link) => link.getAttribute('href') === '/orders?period=2026-12-14..2026-12-14')).toHaveLength(2)
  })

  it('shows the newest purchases, and the others on demand', async () => {
    open(Array.from({ length: 23 }, (_, index) => purchase(`2026-12-16 15:${String(50 - index).padStart(2, '0')}:00`, 300 + index)))

    const table = await screen.findByRole('table')
    expect(within(table).getAllByRole('row')).toHaveLength(1 + 20)
    await userEvent.setup().click(screen.getByRole('button', { name: /all/i }))
    expect(within(table).getAllByRole('row')).toHaveLength(1 + 23)
  })

  it('says so where nothing was bought', async () => {
    open([])

    expect(await screen.findByText('No purchase was timed in this period.')).toBeInTheDocument()
    expect(() => getPart('The typical purchase')).toThrow()
  })
})
