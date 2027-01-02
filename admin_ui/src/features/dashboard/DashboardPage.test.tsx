import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import { forgetLiveSamples } from '@/features/positions/liveSamples'
import type { Health, JournalEntry, MarketCalendar, MarketDayToday, Overview, Position, ServiceHealth, Session, Signal } from '@/lib/types'
import { exits } from '@/test/exits'
import { marketCalendar } from '@/test/marketCalendar'
import { early, marketDayToday } from '@/test/marketDays'
import { openPosition, overview } from '@/test/overview'
import { service, servicesState } from '@/test/services'
import { WithTrail } from '@/test/WithTrail'

import { DashboardPage } from './DashboardPage'

const SESSION: Session = {
  authenticated: true,
  version: '0.33.0',
  timezone: 'Europe/Paris',
  actions_enabled: true,
  config_edit_enabled: true,
  backtests_enabled: true,
  totp_enabled: false,
  restart_required: false,
}

const HEALTH: Health = {
  version: '0.33.0',
  checked_at: '2026-10-23T14:00:00Z',
  status: 'ok',
  services: [],
  queues: [],
  watchlist: null,
  config_modified_at: '2026-10-23T12:00:00Z',
}

/** What the server keeps of the day, and whether it still answers: changed by a test between two reads. */
let signals: Signal[] = []
let journal: JournalEntry[] = []
let closed: Position[] = []
let services: ServiceHealth[] = []
let healthFails = false
let stopped = false

/** A signal as the web server holds it, received on the day of `overview()` at that minute of 16:00 Paris. */
function signal(seq: number, indice = 'us100'): Signal {
  const at = `2026-10-23T14:${String(seq).padStart(2, '0')}:00Z`
  return { action: 'long', indice, signal_uuid: `signal-${seq}`, signal_timestamp: at, alert_timestamp: at, received_timestamp: at, seq }
}

/** What the trader did with one: a line of its journal. */
function decided(seq: number, changes: Partial<JournalEntry> = {}): JournalEntry {
  const at = `2026-10-23T14:${String(seq).padStart(2, '0')}:00Z`
  return {
    signal_uuid: `00000000-0000-4000-8000-0000000000${String(seq).padStart(2, '0')}`, action: 'long', indice: 'us100', confidence: null,
    signal_timestamp: at, received_timestamp: at, decided_at: at, outcome: 'refused', reason: 'Cooldown active after last loss', position_id: null,
    order_id: null, ...changes,
  } as JournalEntry
}

// A weekend unless a test says otherwise: no session, and no line of it.
const NO_SESSION = marketDayToday({ session: 'none', current: null, windows: [] })

function serve(answer: Overview, calendar: MarketCalendar = marketCalendar(), today: MarketDayToday = NO_SESSION) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      if (stopped) throw new TypeError('Failed to fetch')
      if (healthFails && path === '/api/system/health') {
        return new Response(JSON.stringify({ detail: 'The database does not answer.' }), { status: 503, headers: { 'Content-Type': 'application/json' } })
      }
      const body =
        path === '/api/overview'
          ? answer
          : path === '/api/system/health'
            ? { ...HEALTH, services }
            : path === '/api/signals'
              ? { items: signals }
              : path === '/api/journal?from=2026-10-23&to=2026-10-23&limit=500'
                ? { items: journal, total: journal.length }
                : path === '/api/positions?status=closed&from=2026-10-23&to=2026-10-23&limit=2000'
                  ? { items: closed, total: closed.length }
                  : /^\/api\/positions\/\d+\/chart$/.test(path)
                    ? { turbo: null, index: null, day: null, signal: null }
                    : path === '/api/market-calendar'
                      ? calendar
                      : path === '/api/market-days/today'
                        ? today
                        : path === '/api/system/services'
                          ? servicesState({ services: [service('watchlist_manager', 'Watchlist manager')] })
                          : null
      if (body === null) throw new Error(`Unexpected request: ${path}`)
      return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
}

function renderDashboard() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
      <QueryClientProvider client={queryClient}>
        <ToastProvider>
          <MemoryRouter>
            <WithTrail>
              <DashboardPage />
            </WithTrail>
          </MemoryRouter>
        </ToastProvider>
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
  return queryClient
}

beforeEach(() => {
  sessionStorage.clear()
  forgetLiveSamples()
  signals = []
  journal = []
  closed = []
  services = []
  healthFails = false
  stopped = false
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('the dashboard', () => {
  it('gives each open position a card: what it makes, where WATA sells it, its chart, and the way out', async () => {
    serve(overview({
      open_positions: [
        openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: exits() }),
        openPosition('5003', 'TURBO SHORT NASDAQ-100 KO 25900 SG', { action: 'short', exits: null }),
      ],
    }))
    renderDashboard()

    const list = await screen.findByRole('list', { name: 'Open positions' })
    const [one, other] = within(list).getAllByRole('listitem').filter((item) => item.parentElement === list)
    expect(within(one).getByText('TURBO LONG NASDAQ-100 KO 24150 SG')).toBeInTheDocument()
    expect(one).toHaveTextContent('+0.95%+€20.80')
    expect(one).toHaveTextContent('Sold at −15.00% (€7.16, stop-loss) or +1.50% (€8.55, the day’s target)')
    expect(one).toHaveTextContent('Knock-out at 24,150, about 182 points away (0.75%)')
    expect(within(one).getByRole('button', { name: /^Close/ })).toBeInTheDocument()
    // Neither turbo is recorded here: each is drawn by what the position monitor publishes.
    expect(await within(one).findByRole('img', { name: 'Performance of TURBO LONG NASDAQ-100 KO 24150 SG over the last 15 minutes' })).toBeInTheDocument()
    expect(within(other).getByText('Short')).toBeInTheDocument()
    expect(other).toHaveTextContent('Where WATA sells it is not known: its configuration cannot be read.')
    expect(other).not.toHaveTextContent('Sold at')
  })

  it('gives the day’s profit with the days before it, a bar each, today last', async () => {
    serve(overview())
    renderDashboard()

    expect(await screen.findByText('+€4.20')).toBeInTheDocument()
    expect(screen.getByText('1 closed trade')).toBeInTheDocument()
    expect(
      screen.getByRole('img', { name: 'Profit and loss of the last 3 days with a trade, today last: from +€12.40 to +€4.20, high +€12.40, low −€5.00' }),
    ).toBeInTheDocument()
  })

  it('says what the day would be were everything sold now, and counts it against the target', async () => {
    const held = [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: exits() })]
    const day = { ...overview().day, if_sold_now_percent: 1.45 }
    serve(overview({ open_positions: held, day }))
    const queryClient = renderDashboard()

    const said = await screen.findByText('If sold now', { exact: false })
    expect(said).toHaveTextContent('If sold now +1.45%')
    // 1.45 of the 2% wanted, and not the 0.5 the closed trades alone made.
    expect(screen.getByRole('meter', { name: 'The day, were everything sold now, against the target' })).toHaveAttribute('aria-valuenow', '73')

    // Under zero with it, the bar is the one of the loss.
    serve(overview({ open_positions: held, day: { ...day, if_sold_now_percent: -1.5 } }))
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
    expect(await screen.findByRole('meter', { name: 'The day, were everything sold now, against the maximum loss' })).toHaveAttribute('aria-valuenow', '50')

    // Nothing held: the closed trades alone.
    serve(overview())
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
    expect(await screen.findByText('Compounded over the closed trades')).toBeInTheDocument()
    expect(screen.getByRole('meter', { name: 'Day performance against the target' })).toHaveAttribute('aria-valuenow', '25')
  })

  it('counts what is held against the target it is sold by, when another was saved since', async () => {
    const followed = exits({ saved_since: true, day_target: { target_percent: 5, sells_at: null } })
    serve(overview({
      open_positions: [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: followed })],
      day: { ...overview().day, if_sold_now_percent: 1.45 },
    }))
    renderDashboard()

    expect(await screen.findByText('target +5.00%')).toBeInTheDocument()
    expect(screen.getByRole('meter', { name: 'The day, were everything sold now, against the target' })).toHaveAttribute('aria-valuenow', '29')
  })

  it('gives New York’s time beside the session’s, and the US open in the latter', async () => {
    serve(overview())
    renderDashboard()

    await screen.findByText('No open position.')
    // The board is named as ioiti-ui names it, each row read as its time and its city.
    const boards = screen.getAllByRole('region', { name: 'World times' })
    expect(boards.length).toBeGreaterThan(0)
    expect(within(boards[0]).getByText(/^\d\d:\d\d, New York$/)).toBeInTheDocument()
    expect(within(boards[0]).getByText(/^\d\d:\d\d, Paris$/)).toBeInTheDocument()
    expect(within(boards[0]).getByText(/^US OPEN \d\d:\d\d PARIS · [56] H APART$/)).toBeInTheDocument()
  })

  it('says every reason that holds the next entry back, each gone as it is lifted, then that it is open', async () => {
    serve(overview({ entries_paused_since: '2026-10-23T09:00:00Z', market_closed_today: true }))
    const queryClient = renderDashboard()
    const paused = await screen.findByText('Paused by the operator')
    const reasons = within(paused.closest('ul')!)
    expect(reasons.getAllByRole('listitem').map((reason) => reason.textContent)).toEqual(['Paused by the operator', 'Today is a closed date'])
    expect(screen.getByText('Blocked')).toBeInTheDocument()

    serve(overview({ market_closed_today: true }))
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
    await waitFor(() => expect(reasons.getAllByRole('listitem').map((reason) => reason.textContent)).toEqual(['Today is a closed date']))
    expect(screen.getByText('Blocked')).toBeInTheDocument()

    serve(overview())
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
    await waitFor(() => expect(reasons.queryAllByRole('listitem')).toHaveLength(0))
    expect(screen.getByText('Open')).toBeInTheDocument()
    expect(screen.getByText('Not paused, in trading hours, within the daily limits, no cooldown')).toBeInTheDocument()
  })

  it('says the next day off of the day so far, leading to its line of the Market calendar', async () => {
    serve(overview())
    renderDashboard()

    const line = await screen.findByRole('link', { name: 'Thu 24 Dec: the US market closes early at 13:00 New York (Christmas Eve)' })
    expect(line).toHaveAttribute('href', '/market-calendar?year=2026#d-2026-12-24')
  })

  it('leads to the Market calendar when no day off is known ahead', async () => {
    serve(overview(), marketCalendar({ days: [] }))
    renderDashboard()

    expect(await screen.findByRole('link', { name: 'none known ahead' })).toHaveAttribute('href', '/market-calendar')
  })

  it('says what today’s session looks like so far, leading to its panel of Market days', async () => {
    serve(overview(), marketCalendar(), marketDayToday())
    renderDashboard()

    const line = await screen.findByRole('link', {
      name: 'Before the US open, after 60 min: range · quiet. Sessions that looked quiet ended quiet 7 of 9',
    })
    expect(line).toHaveAttribute('href', '/market-days?day=2026-11-06&month=2026-11&window=before_us')
  })

  it('says the type of the window that is over, and nothing of a day without a session', async () => {
    const over = marketDayToday({ session: 'over', current: 'us' })
    over.windows = over.windows.map((window) => ({
      ...window, state: 'over', minutes_in: null, status: 'typed', type: { shape: 'trend_down', direction: 'down', size: 'expansion' }, early: early(60),
    }))
    serve(overview(), marketCalendar(), over)
    renderDashboard()

    expect(await screen.findByRole('link', { name: 'US session, over: trend down · expansion' })).toHaveAttribute(
      'href',
      '/market-days?day=2026-11-06&month=2026-11&window=us',
    )
  })

  it('marks the signal that comes in, and none of those there before', async () => {
    signals = [signal(2), signal(1, 'germany40')]
    serve(overview())
    const queryClient = renderDashboard()
    const list = await screen.findByRole('list', { name: 'Today’s signals' })
    const rows = () => within(list).getAllByRole('listitem')
    expect(rows().map((row) => row.hasAttribute('data-arrived'))).toEqual([false, false])

    signals = [signal(3), ...signals]
    await act(() => queryClient.refetchQueries({ queryKey: ['signals'] }))

    await waitFor(() => expect(rows().map((row) => row.hasAttribute('data-arrived'))).toEqual([true, false, false]))
  })

  it('says of each signal of the day what WATA did, why, and the trade it gave', async () => {
    journal = [
      decided(40, { outcome: 'executed', reason: null, position_id: '5002' }),
      decided(30, { action: 'short' }),
      decided(20, { outcome: 'executed', reason: null, position_id: '5001' }),
    ]
    closed = [openPosition('5001', 'TURBO LONG NASDAQ-100 KO 24150 SG', { position_status: 'Closed', position_total_performance_percent: -0.96, position_profit_loss: -2.8 })]
    signals = [{ ...signal(41), signal_uuid: '00000000-0000-4000-8000-000000000041' }, signal(5, 'germany40')]
    // The last signal of the other index came the day before: it is not today's.
    signals[1].received_timestamp = '2026-10-22T14:05:00Z'
    serve(overview({ open_positions: [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: exits() })] }))
    renderDashboard()

    const list = await screen.findByRole('list', { name: 'Today’s signals' })
    await waitFor(() => expect(within(list).getAllByRole('listitem')).toHaveLength(4))
    await waitFor(() => expect(list).toHaveTextContent('−0.96%'))
    expect(within(list).getAllByRole('listitem').map((row) => row.textContent)).toEqual([
      '16:41LongNot decided yet',
      '16:40LongExecutedheld, +0.95%',
      '16:30ShortRefusedCooldown active after last loss',
      '16:20LongExecuted−0.96% −€2.80',
    ])
    expect(screen.getByText('4 signals: 2 executed, 1 refused, 1 not decided yet')).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: /^The signal of 23 Oct.*16:30/ })).toHaveAttribute('href', `/signals/${journal[1].signal_uuid}`)
    // Nothing is kept yet of the one the trader has not decided: its page would answer that there is none.
    expect(within(list).queryByRole('link', { name: /^The signal of 23 Oct.*16:41/ })).not.toBeInTheDocument()
    expect(within(list).getByRole('link', { name: 'Position 5001' })).toBeInTheDocument()
  })

  it('says old what a held trade makes once the position monitor has said nothing for a minute', async () => {
    journal = [decided(40, { outcome: 'executed', reason: null, position_id: '5002' })]
    const seen = new Date(Date.now() - 90_000).toISOString()
    serve(overview({ open_positions: [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: exits(), live_observed_at: seen })] }))
    renderDashboard()

    const list = await screen.findByRole('list', { name: 'Today’s signals' })
    expect(await within(list).findByText('(stale)', { exact: false })).toBeInTheDocument()
  })

  it('lists the newest signals of a long day, and the others once asked', async () => {
    const user = userEvent.setup()
    journal = Array.from({ length: 12 }, (_, index) => decided(50 - index))
    serve(overview())
    renderDashboard()

    const list = await screen.findByRole('list', { name: 'Today’s signals' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(8)
    expect(screen.getByText('The newest 8 of 12 signals.')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Show all 12' }))
    expect(within(list).getAllByRole('listitem')).toHaveLength(12)
  })

  it('says there is no signal on a day without one', async () => {
    serve(overview())
    renderDashboard()

    expect(await screen.findByText('No signal today.')).toBeInTheDocument()
  })

  it('says why the services cannot be told of, rather than nothing', async () => {
    healthFails = true
    serve(overview())
    renderDashboard()

    expect(await screen.findByRole('heading', { name: 'Services' })).toBeInTheDocument()
    expect(await screen.findByText(/The database does not answer\./)).toBeInTheDocument()
  })

  it('shows the services only while one of them needs a look', async () => {
    services = [{ id: 'trader', name: 'Trader', status: 'ok', detail: 'Polling' }]
    serve(overview())
    const queryClient = renderDashboard()
    await screen.findByText('No open position.')
    await waitFor(() => expect(queryClient.getQueryData(['health'])).toBeDefined())
    expect(screen.queryByText('Services that need a look')).not.toBeInTheDocument()
    expect(screen.queryByText('Trader')).not.toBeInTheDocument()

    services = [...services, { id: 'watchlist_manager', name: 'Watchlist manager', status: 'warning', detail: '1 of 2 turbos is old' }]
    await act(() => queryClient.refetchQueries({ queryKey: ['health'] }))

    const list = await screen.findByRole('list', { name: 'Services that need a look' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(1)
    expect(list).toHaveTextContent('Watchlist manager1 of 2 turbos is old')
    // Its log and its restart are there, where the trouble is said.
    expect(within(list).getByRole('link', { name: 'Log of Watchlist manager' })).toHaveAttribute('href', '/logs?service=wata-watchlist-manager&level=WARNING')
    await userEvent.click(await within(list).findByRole('button', { name: 'Restart Watchlist manager' }))
    expect(await screen.findByRole('dialog', { name: 'Restart the watchlist manager' })).toBeInTheDocument()
  })

  it('marks a position that opens', async () => {
    const answer = overview({ open_positions: [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG')] })
    serve(answer)
    const queryClient = renderDashboard()
    const list = await screen.findByRole('list', { name: 'Open positions' })

    serve({ ...answer, open_positions: [openPosition('5003', 'TURBO LONG NASDAQ-100 KO 24200 SG'), ...answer.open_positions!] })
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))

    const cards = () => within(list).getAllByRole('listitem').filter((item) => item.parentElement === list)
    await waitFor(() => expect(cards().map((row) => row.hasAttribute('data-arrived'))).toEqual([true, false]))
  })

  it('says its figures live, then cut off and old once the server no longer answers', async () => {
    serve(overview({ open_positions: [openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG')] }))
    const queryClient = renderDashboard()
    const list = await screen.findByRole('list', { name: 'Open positions' })
    // The page alone says it, in its header: the chart of a turbo that is not recorded writes its figure no second time.
    expect(await screen.findByText('Live')).toBeInTheDocument()
    expect(within(list).getByText('No recorded price of its turbo to draw', { exact: false })).toBeInTheDocument()
    expect(within(list).queryByText('(stale)', { exact: false })).not.toBeInTheDocument()

    stopped = true
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))

    expect(await screen.findByText('Cut off')).toBeInTheDocument()
    expect(screen.queryByText('Live')).not.toBeInTheDocument()
    // The best so far, the performance now, what selling would bring, and the bid.
    expect(within(list).getAllByText('(stale)', { exact: false })).toHaveLength(4)

    stopped = false
    await act(() => queryClient.refetchQueries({ queryKey: ['overview'] }))
    expect(await screen.findByText('Live')).toBeInTheDocument()
    expect(within(list).queryByText('(stale)', { exact: false })).not.toBeInTheDocument()
  })

  it('draws nothing live without an open position', async () => {
    serve(overview())
    renderDashboard()

    expect(await screen.findByText('No open position.')).toBeInTheDocument()
    expect(screen.queryByRole('figure')).not.toBeInTheDocument()
  })
})
