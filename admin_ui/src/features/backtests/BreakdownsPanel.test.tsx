import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { BacktestBreakdowns, BacktestGroupRow } from '@/lib/types'
import { findAlert } from '@/test/alerts'
import { RUN_ID } from '@/test/backtests'
import { WithTrail } from '@/test/WithTrail'

import { BreakdownsPanel } from './runPanels'

function group(name: string, value: string | number, trades: number, profit = 0): BacktestGroupRow {
  return {
    [name]: value, trade_count: trades, win_count: trades, loss_count: 0, win_rate: trades ? 100 : null, profit_loss: profit,
    average_percent: trades ? 1.5 : null, average_best_percent: trades ? 2 : null,
  }
}

const PLAIN: BacktestBreakdowns['groups'] = {
  hour: [group('hour', 9, 3, 30)],
  weekday: [group('weekday', 'Tuesday', 3, 30)],
  direction: [group('direction', 'long', 3, 30)],
  exit: [group('exit', 'Take-profit', 3, 30)],
  confidence: [group('confidence', 'No confidence', 3, 30)],
  holding: [group('holding', 'Under 5 min', 3, 30)],
  turbo_price: [group('price', '5 to 7', 3, 30)],
  issuer: [group('issuer', 'SG', 3, 30)],
}

const TYPED: BacktestBreakdowns = {
  trades: 3,
  groups: {
    ...PLAIN,
    shape: [group('group', 'trend_up', 2, 20), group('group', 'trend_down', 0), group('group', 'range', 1, 10)],
    size: [group('group', 'quiet', 1, 10), group('group', 'expansion', 2, 20)],
    gap: [group('group', 'gap_up', 2, 20), group('group', 'flat', 1, 10)],
    us_open: [group('group', 'Open rose', 3, 30)],
    news: [group('group', 'No news', 3, 30)],
  },
  given_back: { average_given_back: 0.4, turned_negative_count: 0, turned_negative_percent: 0 },
  day_kinds: {
    handed: true, asset: 'capital/US100', window: 'day', thresholds: '0123456789ab', made_at: '2026-12-07T08:00:00+00:00',
    typed: 2, days: 2, current: true,
  },
}

const FORMER: BacktestBreakdowns = {
  trades: 3,
  groups: {
    ...PLAIN,
    volatility: [group('group', 'Calm', 3, 30)],
    day_type: [group('group', 'Back and forth', 3, 30)],
    gap: [group('group', 'No gap', 3, 30)],
    us_open: [group('group', 'Open rose', 3, 30)],
    news: [group('group', 'No news', 3, 30)],
  },
  given_back: { average_given_back: 0.4, turned_negative_count: 0, turned_negative_percent: 0 },
  day_kinds: null,
}

let answer: BacktestBreakdowns = TYPED

/** The groups' own table (the chart above it has one of its own, for screen readers), by its first heading. */
function groupsOf(heading: string): string[] {
  const table = screen.getByRole('columnheader', { name: heading }).closest('table') as HTMLElement
  return within(table).getAllByRole('rowheader').map((cell) => cell.textContent ?? '')
}

function renderPanel() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/backtests/${RUN_ID}`]}>
        <WithTrail>
          <BreakdownsPanel runId={RUN_ID} />
        </WithTrail>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  answer = TYPED
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      if (path === `/api/backtests/${RUN_ID}/breakdowns`) return new Response(JSON.stringify(answer), { status: 200 })
      throw new Error(`Unexpected request: ${path}`)
    }),
  )
})

afterEach(() => vi.unstubAllGlobals())

describe('BreakdownsPanel', () => {
  it('splits the trades by their session’s shape and size, in the Market days page’s words', async () => {
    const user = userEvent.setup()
    renderPanel()

    const choices = within(await screen.findByRole('group', { name: 'Trades grouped by' }))
    expect(choices.getByRole('button', { name: 'Session size' })).toBeInTheDocument()
    // A run typed by the page has none of the groups of before.
    expect(choices.queryByRole('button', { name: 'Day volatility' })).not.toBeInTheDocument()
    expect(choices.queryByRole('button', { name: 'Kind of day' })).not.toBeInTheDocument()
    // Nothing is said of the types while another split shows.
    expect(screen.queryByText(/Market days page’s types/)).not.toBeInTheDocument()

    await user.click(choices.getByRole('button', { name: 'Session shape' }))

    // The shapes that had a trade, by their names; the empty one left out.
    expect(groupsOf('Session shape')).toEqual(['Trend up', 'Range'])
    expect(screen.getByText(/are the Market days page’s types on capital\/US100, as they were when the run started/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Market days' })).toHaveAttribute('href', '/market-days')
    expect(screen.queryByText(/Sessions are typed with other thresholds/)).not.toBeInTheDocument()

    await user.click(choices.getByRole('button', { name: 'Opening gap' }))
    expect(groupsOf('Opening gap')).toEqual(['Gap up', 'Flat open'])
  })

  it('warns under them when the run was typed with other thresholds than today’s', async () => {
    answer = { ...TYPED, day_kinds: { ...TYPED.day_kinds, current: false } as BacktestBreakdowns['day_kinds'] }
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: 'Session size' }))

    expect(await findAlert()).toHaveTextContent(/Sessions are typed with other thresholds or windows today/)
  })

  it('keeps the groups of a run made before the session types, saying they are its own', async () => {
    answer = FORMER
    const user = userEvent.setup()
    renderPanel()

    const choices = within(await screen.findByRole('group', { name: 'Trades grouped by' }))
    expect(choices.queryByRole('button', { name: 'Session shape' })).not.toBeInTheDocument()
    await user.click(choices.getByRole('button', { name: 'Kind of day' }))

    expect(groupsOf('Kind of day')).toEqual(['Back and forth'])
    expect(await findAlert()).toHaveTextContent(/made before v0.110.0/)
    // Its gap is its own rule's too: the same note under it.
    await user.click(choices.getByRole('button', { name: 'Opening gap' }))
    expect(groupsOf('Opening gap')).toEqual(['No gap'])
    expect(await findAlert()).toHaveTextContent(/made before v0.110.0/)
  })
})
