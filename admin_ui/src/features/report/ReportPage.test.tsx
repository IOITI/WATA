import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Report, TradeSummary } from '@/lib/types'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { ReportPage } from './ReportPage'

const summary = (trades: number, net: number): TradeSummary => ({
  trade_count: trades, wins: net > 0 ? trades : 0, losses: net > 0 ? 0 : trades, win_rate: net > 0 ? 100 : 0, net_profit: net,
  compounded_percent: net / 10, profit_factor: null, max_drawdown: 0, avg_win: 1, avg_loss: 0,
}) as unknown as TradeSummary

const reportOf = (day: string, trades = 3): Report => ({
  report_date: day,
  has_trade_history: true,
  streak: { current_streak: 2, best_streak: 5, last_win_date: day },
  daily_summary: summary(trades, 12),
  by_direction: { long: summary(trades, 12), short: summary(0, 0) },
  cumulative: {},
  last_10_weeks: [],
  last_12_months: [],
  last_5_years: [],
  averages: { weekly_percent: 1, monthly_percent: 4, yearly_percent: 50 },
  milestones: { weekly: [], monthly: [] },
  current_balance: 1234.5,
  balance_recorded_on: day,
  balance_history: [],
})

let asked: string[] = []
let trades = 3

/** The page at an address, read on Monday 21 December 2026 in Paris. */
function open(address: string) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[address]}>
        <SignedIn>
          <WithTrail>
            <ReportPage />
          </WithTrail>
        </SignedIn>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.setSystemTime(new Date('2026-12-21T15:00:00Z'))
  asked = []
  trades = 3
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    asked.push(path)
    const url = new URL(path, 'http://wata')
    // The agent is off: nothing of it on the page.
    if (url.pathname !== '/api/report') return new Response('{}', { status: 404, headers: { 'Content-Type': 'application/json' } })
    return new Response(JSON.stringify(reportOf(url.searchParams.get('day') ?? '2026-12-21', trades)), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the report', () => {
  it('opens on today, before the averages and the account value, and leads to its trades', async () => {
    open('/report')

    const today = (await screen.findByRole('heading', { name: 'Today' })).closest('section') as HTMLElement
    expect(screen.getAllByRole('heading', { level: 2 })[0]).toHaveTextContent('Today')
    expect(today.compareDocumentPosition(screen.getByText('Average week')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(within(today).getByRole('link', { name: 'See the trades' })).toHaveAttribute('href', '/positions?status=closed&period=2026-12-21..2026-12-21')
  })

  it('leads to no trade of a day without one', async () => {
    trades = 0
    open('/report')

    await screen.findByRole('heading', { name: 'Today' })
    expect(screen.queryByRole('link', { name: 'See the trades' })).not.toBeInTheDocument()
  })

  it('steps to the weekday before, over the weekend, and never past today', async () => {
    open('/report')

    expect(await screen.findByRole('link', { name: 'Day before' })).toHaveAttribute('href', '/report?day=2026-12-18')
    expect(screen.queryByRole('link', { name: 'Day after' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Day after' })).toBeDisabled()
  })

  it('steps to a day that has just begun here, and not yet where the services count it', async () => {
    vi.setSystemTime(new Date('2026-12-21T23:30:00Z'))
    open('/report')

    await screen.findByRole('heading', { name: 'The day of 21 Dec 2026' })
    expect(screen.getByRole('link', { name: 'Day after' })).toHaveAttribute('href', '/report?day=2026-12-22')
  })

  it.each(['2026-13-45', '2026-02-31'])('reads an address whose day does not exist (%s) as the report of today', async (day) => {
    open(`/report?day=${day}`)

    await screen.findByRole('heading', { name: 'Today' })
    expect(asked).toContain('/api/report')
    expect(screen.getByRole('link', { name: 'Day before' })).toHaveAttribute('href', '/report?day=2026-12-18')
  })

  it('steps back to today, whose report has no day in its address', async () => {
    open('/report?day=2026-12-18')

    await screen.findByRole('heading', { name: 'The day of 18 Dec 2026' })
    expect(asked).toContain('/api/report?day=2026-12-18')
    expect(screen.getByRole('link', { name: 'Day before' })).toHaveAttribute('href', '/report?day=2026-12-17')
    expect(screen.getByRole('link', { name: 'Day after' })).toHaveAttribute('href', '/report')
  })
})
