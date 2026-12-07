import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, useLocation } from 'react-router'

import type { MarketDays } from '@/lib/types'
import { resetCharts, seriesOf, theChart } from '@/test/fakeCharts'
import { marketDay, marketDayCalibration, marketDays, marketDaySettings, NIGHTLY, OTHER } from '@/test/marketDays'
import { WithTrail } from '@/test/WithTrail'

import { MarketDaysPage } from './MarketDaysPage'

vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)

let answered: MarketDays = marketDays()
let asked: { method: string; path: string; body: unknown }[] = []
let saves: (() => Response) | null = null

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

beforeEach(() => {
  answered = marketDays()
  asked = []
  saves = null
  resetCharts()
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, options: { method?: string; body?: string } = {}) => {
      const method = options.method ?? 'GET'
      asked.push({ method, path, body: options.body ? JSON.parse(options.body) : null })
      const [route] = path.split('?')
      if (route === '/api/market-days') return json(answered)
      if (route === '/api/market-days/days/2026-11-02') return json(marketDay())
      if (route === '/api/market-days/settings' && method === 'GET') return json(marketDaySettings())
      if (route === '/api/market-days/settings' && method === 'PUT') return saves ? saves() : json(marketDaySettings({ revision: 4 }))
      if (route === '/api/market-days/calibration') return json(marketDayCalibration())
      if (route === '/api/market-days/recompute') return json({ asset: 'capital/US100', sessions: 5 }, 202)
      throw new Error(`Unexpected request: ${method} ${path}`)
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function Address() {
  const { search } = useLocation()
  return <output data-testid="address">{search}</output>
}

function renderPage(at = '/market-days') {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[at]}>
        <WithTrail>
          <MarketDaysPage />
          <Address />
        </WithTrail>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function address(): URLSearchParams {
  return new URLSearchParams(screen.getByTestId('address').textContent ?? '')
}

describe('the Market days page', () => {
  it('shows the month of the last session, each session a link that says its type and the day’s best', async () => {
    answered = marketDays({ first: '2026-10-16' })
    renderPage()

    const monday = await screen.findByRole('link', { name: 'Monday 2 November 2026: Trend up · Expansion. Best of the day: Kernel VWAP v6' })
    expect(monday).toHaveAttribute('href', '/market-days?day=2026-11-02&month=2026-11')
    expect(screen.getByRole('heading', { name: 'November 2026' })).toBeInTheDocument()
    // Two results within a hair: no best is named.
    expect(screen.getByRole('link', { name: /^Tuesday 3 November 2026: Range · Quiet\. The best results of the day are within 0\.05 point/ })).toBeInTheDocument()
    // A session too thin for a type is still a session, and says why it has none.
    expect(screen.getByRole('link', { name: 'Friday 6 November 2026: Too few bars' })).toBeInTheDocument()
    // The month before has sessions kept: the way to it is a link; none is kept after today.
    expect(screen.getByRole('link', { name: 'Earlier: October 2026' })).toHaveAttribute('href', '/market-days?month=2026-10')
    // The first request asks nothing the address does not say.
    expect(asked[0]).toMatchObject({ method: 'GET', path: '/api/market-days?by=shape' })
  })

  it('says how many sessions every cell of the matrix holds, and greys those with too few', async () => {
    renderPage()

    const table = await screen.findByRole('table', { name: 'Configurations by shape' })
    const rows = within(table).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    for (const row of rows) {
      // Five kinds of day and every session: six figures, each with its n.
      expect(within(row).getAllByText(/(^|· )n \d+/)).toHaveLength(6)
    }
    expect(within(rows[0]).getByText('5/7 up · n 7')).toBeInTheDocument()
    expect(within(rows[0]).getByText('n 1 · too few')).toBeInTheDocument()
    expect(within(rows[0]).getAllByText('n 0')).toHaveLength(2)
    expect(
      screen.getByText('2 cells tested together against 2,000 shuffles of the sessions: 1 stands apart, false finds held to 10 %. A lead to check on later sessions, not a rule.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/Bought outside every window, and in no cell: 2 trades of Kernel VWAP v6\./)).toBeInTheDocument()
    // A cell without a session cannot be pressed.
    expect(within(rows[0]).getByRole('button', { name: /^Kernel VWAP v6, Mixed: no session\./ })).toBeDisabled()
  })

  it('marks in the calendar the sessions of the cell pressed, and clears the mark', async () => {
    renderPage()

    const cell = await screen.findByRole('button', { name: /^Kernel VWAP v6, Range: −0\.40 % a session on average over 5 sessions/ })
    await userEvent.click(cell)
    expect(address().get('mark')).toBe(`${NIGHTLY.id}:range`)
    expect(screen.getByRole('button', { name: /^Kernel VWAP v6, Range/ })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('link', { name: /^Tuesday 3 November 2026: Range · Quiet.*In the marked cell$/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /^Monday 2 November 2026/ }).getAttribute('aria-label')).not.toMatch(/marked/)
    expect(screen.getByText(/^Marked in the calendar: the 1 session of Kernel VWAP v6, range\./)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('link', { name: 'Clear the mark' }))
    expect(address().has('mark')).toBe(false)
  })

  it('sets the configurations against another kind of day when asked', async () => {
    renderPage()

    await userEvent.click(await screen.findByRole('radio', { name: 'Opening gap' }))
    expect(address().get('by')).toBe('gap')
    await waitFor(() => expect(asked.some((request) => request.path === '/api/market-days?by=gap')).toBe(true))
  })

  it('opens a session beside the calendar: its type, its chart with its marks, and how the configurations did', async () => {
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    expect(await within(panel).findByText(/Trend up/)).toBeInTheDocument()
    expect(within(panel).getByText('Expansion')).toBeInTheDocument()
    expect(within(panel).getByText('ISM 10:00')).toBeInTheDocument()
    // The picked configurations are asked for, on the index shown.
    expect(asked.some((request) => request.path === `/api/market-days/days/2026-11-02?asset=capital%2FUS100&configurations=${NIGHTLY.id}&configurations=${OTHER.id}`)).toBe(true)

    const ranking = within(panel).getByRole('table', { name: 'How the configurations did on this session' })
    const [best, worst] = within(ranking).getAllByRole('row').slice(1)
    expect(within(best).getByText('Best')).toBeInTheDocument()
    expect(within(best).getByRole('link', { name: 'Kernel VWAP v6' })).toHaveAttribute('href', `/backtests/configurations/${NIGHTLY.id}`)
    expect(within(best).getByRole('link', { name: 'Its day' })).toHaveAttribute('href', `/backtests/${NIGHTLY.run}/days/2026-11-02`)
    expect(within(worst).getByText('Worst')).toBeInTheDocument()
    expect(within(worst).getByText('Older code')).toBeInTheDocument()

    // The chart: the minute bars, the average as a line, and the marks of the window.
    const chart = theChart()
    const candles = seriesOf(chart, 'Candlestick')
    expect(candles?.data).toHaveLength(840)
    expect(candles?.markers.map((marker) => marker.text)).toEqual(['Low', 'First hour', 'US open', 'ISM', 'High'])
    expect(seriesOf(chart, 'Line')?.data).toHaveLength(5)
    expect(within(panel).getByText(/it is not a true VWAP/)).toBeInTheDocument()

    // The sessions on either side are links; the key figures are there, the rest on demand.
    expect(within(panel).getByRole('link', { name: 'Session after →' })).toHaveAttribute('href', '/market-days?day=2026-11-03&month=2026-11')
    expect(within(panel).getByText('2.64 %')).toBeInTheDocument()
    expect(within(panel).getByText('Every figure of the window')).toBeInTheDocument()
  })

  it('asks for every configuration that tested the session on demand', async () => {
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    await userEvent.click(await within(panel).findByRole('switch', { name: 'Every configuration' }))
    await waitFor(() => expect(asked.some((request) => request.path.startsWith('/api/market-days/days/2026-11-02?') && request.path.endsWith('every=true'))).toBe(true))
  })

  it('shows the sessions without results while backtests are off', async () => {
    answered = marketDays({ backtests: false, configurations: [], picked: [], matrix: { ...marketDays().matrix, rows: [] } })
    renderPage()

    expect(await screen.findByText(/Backtests are switched off/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /^Monday 2 November 2026/ })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Configurations by kind of day' })).not.toBeInTheDocument()
  })

  it('says what is still being computed, and that an index without sessions has none', async () => {
    answered = marketDays({
      sessions: [], first: null, last: null, from: null, to: null,
      assets: [{ ...marketDays().assets[0], sessions: 0, first: null, last: null, pending: 12 }],
    })
    renderPage()

    expect(await screen.findByText(/Still computing, a few sessions at a time: 12 of capital\/US100\./)).toBeInTheDocument()
    expect(screen.getByText(/No session of capital\/US100 is kept yet/)).toBeInTheDocument()
    // Nothing before, nothing after: the ways to other months are not links.
    expect(screen.queryByRole('link', { name: /^Earlier:/ })).not.toBeInTheDocument()
  })

  it('takes the suggested thresholds into the form and saves them from the revision read', async () => {
    renderPage()

    await userEvent.click(await screen.findByRole('button', { name: 'Thresholds' }))
    const dialog = await screen.findByRole('dialog', { name: 'Thresholds and windows' })
    const straight = await within(dialog).findByRole('spinbutton', { name: 'A trend went at least this straight' })
    expect(straight).toHaveValue('2')
    expect(within(dialog).getByText(/Read from the 190 typed sessions of dukascopy\/us100/)).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Take the suggested values' }))
    expect(straight).toHaveValue('1.8')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(asked.some((request) => request.method === 'PUT')).toBe(true))
    expect(asked.find((request) => request.method === 'PUT')?.body).toEqual({
      revision: 3,
      // Those that differ from their default: the suggested one, and the one changed before.
      thresholds: { trend_walk: 1.8, range_reversals: 4 },
      minimum_days: 5,
      min_coverage: 0.9,
      // Not written here: the windows go on following the trading hours.
      windows: null,
    })
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Thresholds and windows' })).not.toBeInTheDocument())
  })

  it('says so when the thresholds were saved meanwhile, and reads them again', async () => {
    saves = () => json({ detail: 'The settings were changed meanwhile: read them again' }, 409)
    renderPage()

    await userEvent.click(await screen.findByRole('button', { name: 'Thresholds' }))
    const dialog = await screen.findByRole('dialog', { name: 'Thresholds and windows' })
    await within(dialog).findByRole('spinbutton', { name: 'A trend went at least this straight' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    expect(await within(dialog).findByText('The settings were changed meanwhile: read them again')).toBeInTheDocument()
    await waitFor(() => expect(asked.filter((request) => request.method === 'GET' && request.path === '/api/market-days/settings')).toHaveLength(2))
  })

  it('computes the sessions again only once confirmed', async () => {
    renderPage()

    await userEvent.click(await screen.findByRole('button', { name: 'Compute again' }))
    const dialog = await screen.findByRole('dialog', { name: 'Compute the sessions again' })
    expect(within(dialog).getByText(/comes back without figures/)).toBeInTheDocument()
    expect(asked.some((request) => request.path === '/api/market-days/recompute')).toBe(false)

    await userEvent.click(within(dialog).getByRole('button', { name: 'Compute them again' }))
    await waitFor(() => expect(asked.find((request) => request.path === '/api/market-days/recompute')).toMatchObject({ method: 'POST', body: { asset: 'capital/US100' } }))
  })
})
