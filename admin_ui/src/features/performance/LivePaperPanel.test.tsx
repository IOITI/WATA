import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import type { LivePaper, LivePaperDay } from '@/lib/types'

import { LivePaperPanel } from './LivePaperPanel'

const day = (changes: Partial<LivePaperDay>): LivePaperDay => ({
  day: '2026-10-14', real_percent: -13.2, paper_percent: -13.5, paper_state: 'done', paper_run_id: '20261014-210000-aaaaaa', paper_trades: 2, ...changes,
})

function show(days: LivePaperDay[]) {
  const answer: LivePaper = { days, reference: null }
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(answer), { status: 200, headers: { 'Content-Type': 'application/json' } })))
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <LivePaperPanel enabled />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('says which days are counted on the account, and what that means', async () => {
  show([day({ on_account: true }), day({ day: '2026-10-13' })])

  const rows = (await screen.findAllByRole('row')).slice(1)
  expect(within(rows[0]).getByText('on the account')).toBeInTheDocument()
  expect(within(rows[1]).queryByText('on the account')).not.toBeInTheDocument()
  expect(screen.getByText(/orders were sized to the day’s loss: both results are what the account did/)).toBeInTheDocument()
})

it('shows two weeks of days, and the others on demand', async () => {
  show(Array.from({ length: 12 }, (_, index) => day({ day: `2026-10-${14 - index}`.replace(/-(\d)$/, '-0$1') })))

  expect(await screen.findByText('The newest 10 of 12 days.')).toBeInTheDocument()
  expect(screen.getAllByRole('row')).toHaveLength(1 + 10)
  await userEvent.setup().click(screen.getByRole('button', { name: /all/i }))
  expect(screen.getAllByRole('row')).toHaveLength(1 + 12)
})

it('says nothing of it while no day is', async () => {
  show([day({})])

  expect(await screen.findAllByRole('row')).toHaveLength(2)
  expect(screen.queryByText(/on the account/)).not.toBeInTheDocument()
})
