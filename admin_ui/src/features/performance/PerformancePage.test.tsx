import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { DailyPerformance, EdgeOwner, Performance, Session } from '@/lib/types'
import { WithTrail } from '@/test/WithTrail'

import { PerformancePage } from './PerformancePage'

const SESSION: Session = {
  authenticated: true,
  version: '0.32.0',
  timezone: 'Europe/Paris',
  actions_enabled: true,
  config_edit_enabled: true,
  backtests_enabled: true,
  totp_enabled: false,
  restart_required: false,
}

function day(date: string, profit: number, trades: number, won: number): DailyPerformance {
  return {
    day_date: date,
    trade_count: trades,
    win_count: won,
    loss_count: trades - won,
    profit_loss: profit,
    cumulative_profit_loss: profit,
    performance_percent: profit / 10,
  }
}

const PERFORMANCE: Performance = {
  from: '2026-10-19',
  to: '2026-10-23',
  timezone: 'Europe/Paris',
  summary: {
    trade_count: 4,
    win_count: 2,
    loss_count: 2,
    win_rate: 50,
    profit_loss: 7.4,
    trading_days: 2,
    winning_days: 1,
    average_trade_percent: 0.4,
    best_day: { day_date: '2026-10-20', profit_loss: 12.4 },
    worst_day: { day_date: '2026-10-22', profit_loss: -5 },
  } as Performance['summary'],
  daily: [day('2026-10-20', 12.4, 3, 2), day('2026-10-22', -5, 1, 0)],
  by_action: [],
  by_instrument: [{ instrument_name: 'TURBO LONG NASDAQ-100 KO 24150 SG', action: 'long', trade_count: 4, profit_loss: 7.4 }],
}

/** The live trades since their reference, doing as it did. */
const EDGE: EdgeOwner = {
  owner: 'live', name: 'the live trades', mode: null, since: '2026-09-01', model: null, verdict: 'as_expected', main: 'real', cone: null,
  reference: { run_id: '20260831-120000-aaaaaa', name: 'Replay of August', done: true, days: 21, first_day: '2026-08-01', last_day: '2026-08-31', stale: false, made_with: '1.10.0' },
  tracks: {
    real: {
      verdict: 'as_expected', reasons: [], n: 40, cumulative: 3.2, rank: 48, drawdown: -2, drawdown_rank: 60, streak: 2, streak_rank: 70,
      cusum: 0.4, h: 4.2, alarm_at: null, trades_to_tell: 74, progress: 0.5, settings_differ: [],
    },
  },
}

let edge: EdgeOwner | null = EDGE

beforeEach(() => {
  edge = EDGE
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
      if (path.startsWith('/api/performance')) return json(PERFORMANCE)
      if (path.startsWith('/api/edge-watch/live')) return edge ? json(edge) : json({ detail: 'No live reference' }, 404)
      if (path.startsWith('/api/backtests/paper/live')) return json({ days: [], reference: null })
      throw new Error(`Unexpected request: ${path}`)
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function open() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/performance']}>
        <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
          <WithTrail>
            <PerformancePage />
          </WithTrail>
        </AuthContext.Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('the Performance page', () => {
  it('lays the days of the period out as a calendar, by week', async () => {
    const { container } = open()

    const panel = (await screen.findByRole('heading', { name: 'Calendar' })).closest('section') as HTMLElement
    expect(within(panel).getByRole('img', { name: /^Profit and loss of each day, as a calendar\./ })).toBeInTheDocument()
    expect(within(panel).getByText('1 day won, 1 lost')).toBeInTheDocument()
    // The five weekdays of the period's one week, the weekend after it not reached yet.
    expect(container.querySelectorAll('section rect.cj-cell')).toHaveLength(5)
  })

  it('leads from a day, the best, the worst and an instrument to their trades', async () => {
    open()

    await screen.findByRole('heading', { name: 'Calendar' })
    const hrefs = screen.getAllByRole('link').map((link) => link.getAttribute('href'))
    const closed = (days: string) => `/positions?status=closed&period=${days}`
    // The best day and the worst: in the tile, then in the table of the days.
    expect(hrefs.filter((href) => href === closed('2026-10-20..2026-10-20'))).toHaveLength(2)
    expect(hrefs.filter((href) => href === closed('2026-10-22..2026-10-22'))).toHaveLength(2)
    expect(screen.getByRole('link', { name: 'TURBO LONG NASDAQ-100 KO 24150 SG' })).toHaveAttribute(
      'href', `${closed('2026-10-19..2026-10-23')}&q=TURBO+LONG+NASDAQ-100+KO+24150+SG`,
    )
  })

  it('has what the days chosen say nothing of last, under its own title, and its word at the top', async () => {
    open()

    const word = await screen.findByRole('link', { name: 'As expected after 40 trades, +3.20%' })
    expect(word).toHaveAttribute('href', '#edge-watch')
    const group = screen.getByRole('region', { name: 'Is it still working?' })
    expect(within(group).getByText(/whatever the days chosen above/)).toBeInTheDocument()
    expect(within(group).getByRole('heading', { name: 'Edge Watch: broken, or just unlucky?' })).toBeInTheDocument()
    expect(within(group).getByRole('heading', { name: 'Paper days of the signals received' })).toBeInTheDocument()
    const calendar = screen.getByRole('heading', { name: 'Calendar' })
    expect(word.compareDocumentPosition(calendar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(calendar.compareDocumentPosition(group) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('says nothing of it at the top while no reference judges the trades', async () => {
    edge = null
    open()

    expect(await screen.findByText(/^No live reference/)).toBeInTheDocument()
    expect(screen.queryByText(/^Edge Watch, since/)).not.toBeInTheDocument()
  })
})
