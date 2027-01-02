import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, useLocation } from 'react-router'

import type { MarketDayAlike, MarketDayDetail, MarketDays } from '@/lib/types'
import { resetCharts, seriesOf, theChart } from '@/test/fakeCharts'
import { findPart } from '@/test/parts'
import { stubPhone } from '@/test/phone'
import {
  cell,
  early,
  marketDay,
  marketDayAlike,
  marketDayCalibration,
  marketDays,
  marketDaySettings,
  MATRIX,
  NIGHTLY,
  OTHER,
  PAPER,
  REAL,
  RULE,
  session,
  SESSIONS,
  twin,
} from '@/test/marketDays'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { MarketDaysPage } from './MarketDaysPage'

vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)

let answered: MarketDays = marketDays()
let detail: MarketDayDetail = marketDay()
let alike: MarketDayAlike = marketDayAlike()
// The session after, which the panel goes to.
const TUESDAY = marketDay({ day: '2026-11-03', weekday: 'Tuesday', earlier: '2026-11-02', later: '2026-11-04', releases: [] })
let asked: { method: string; path: string; body: unknown }[] = []
let saves: (() => Response) | null = null

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

beforeEach(() => {
  answered = marketDays()
  detail = marketDay()
  alike = marketDayAlike()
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
      if (route === '/api/market-days/days/2026-11-02') return json(detail)
      if (route === '/api/market-days/days/2026-11-02/alike') return json(alike)
      if (route === '/api/market-days/days/2026-11-03') return json(TUESDAY)
      if (route === '/api/market-days/days/2026-11-03/alike') return json({ ...alike, day: '2026-11-03' })
      if (route === '/api/market-days/settings' && method === 'GET') return json(marketDaySettings())
      if (route === '/api/market-days/settings' && method === 'PUT') return saves ? saves() : json(marketDaySettings({ revision: 4 }))
      if (route === '/api/market-days/notes') return json({ total: 0, offset: 0, notes: [], next_offset: null, by_cause: {} })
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
          <SignedIn>
            <MarketDaysPage />
            <Address />
          </SignedIn>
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

  it('marks the sessions somebody noted, with what for', async () => {
    answered = marketDays({ noted: { '2026-11-03': { notes: 2, causes: ['whipsaw', 'spread'] } } })
    renderPage()

    const tuesday = await screen.findByRole('link', { name: /^Tuesday 3 November 2026: .*2 notes: Whipsaw, Wide spread$/ })
    expect(tuesday.querySelector('svg')).not.toBeNull()
    expect(screen.getByRole('link', { name: /^Monday 2 November 2026/ }).querySelector('svg')).toBeNull()
    expect(within(screen.getByRole('list', { name: 'What the marks are' })).getByText('Noted')).toBeInTheDocument()
  })

  it('says how many sessions every cell of the matrix holds, and greys those with too few', async () => {
    renderPage()

    const table = await screen.findByRole('table', { name: 'Configurations by shape' })
    const rows = within(table).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    for (const row of rows) {
      // Five kinds of day, each with its n under its figure, and every session in the row's heading.
      expect(within(row).getAllByText(/(^|· )n \d+/)).toHaveLength(6)
      expect(within(row).getByRole('rowheader')).toHaveTextContent(/All sessions: .* · n \d+/)
    }
    expect(within(rows[0]).getByText('5/7 up · n 7')).toBeInTheDocument()
    expect(within(rows[0]).getByText('n 1 · too few')).toBeInTheDocument()
    expect(within(rows[0]).getAllByText('n 0')).toHaveLength(2)
    // A cell is named by its figure, what sets it apart and what it rests on, then where it stands.
    expect(within(rows[0]).getByRole('button', { name: '+1.20%, Stands apart, 5/7 up · n 7: Kernel VWAP v6, Trend up' })).toBeInTheDocument()
    // Too few sessions: written, greyed, never tinted, and it does not set what the strongest tint stands for.
    const few = within(rows[0]).getByRole('button', { name: /n 1 · too few: Kernel VWAP v6, / })
    expect(few).toHaveClass('text-muted-foreground')
    expect(few.style.getPropertyValue('--matrix-tint')).toBe('')
    expect(within(rows[0]).getByRole('button', { name: /^\+1\.20%/ }).style.getPropertyValue('--matrix-tint')).toMatch(/--chart-positive\) 40%/)
    expect(
      screen.getByText('2 cells tested together against 2,000 shuffles of the sessions: 1 stands apart, false finds held to 10%. A lead to check on later sessions, not a rule.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/Bought outside every window, and in no cell: 2 trades of Kernel VWAP v6\./)).toBeInTheDocument()
    // A cell without a session is no button: nothing of it to mark.
    expect(within(rows[0]).queryByRole('button', { name: /Mixed$/ })).not.toBeInTheDocument()
    // A row's heading leads to its configuration.
    expect(within(rows[0]).getByRole('link', { name: 'Kernel VWAP v6' })).toHaveAttribute('href', `/backtests/configurations/${NIGHTLY.id}`)
  })

  it('marks in the calendar the sessions of the cell pressed, lists them, and clears the mark', async () => {
    renderPage()

    const cell = await screen.findByRole('button', { name: /^−0\.40%.*: Kernel VWAP v6, Range$/ })
    expect(cell).toHaveAttribute('aria-pressed', 'false')
    await userEvent.click(cell)
    expect(address().get('mark')).toBe(`${NIGHTLY.id}:range`)
    expect(screen.getByRole('button', { name: /: Kernel VWAP v6, Range$/ })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('link', { name: /^Tuesday 3 November 2026: Range · Quiet.*In the marked cell$/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /^Monday 2 November 2026/ }).getAttribute('aria-label')).not.toMatch(/marked/)
    // The calendar shows one month: its sessions are listed under the table, each leading to its panel, with its result.
    expect(screen.getByText(/^The one session of Kernel VWAP v6, range, ringed in the calendar\./)).toHaveAttribute('role', 'status')
    const listed = screen.getByRole('list', { name: 'Sessions of the cell' })
    expect(within(listed).getAllByRole('listitem').map((item) => item.textContent)).toEqual(['03 Nov 2026 +0.50%'])
    expect(screen.queryByRole('button', { name: /^Show (all|fewer)/ })).not.toBeInTheDocument()
    expect(within(listed).getByRole('link', { name: '03 Nov 2026' })).toHaveAttribute(
      'href',
      `/market-days?mark=${encodeURIComponent(`${NIGHTLY.id}:range`)}&day=2026-11-03&month=2026-11`,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Clear the mark' }))
    expect(address().has('mark')).toBe(false)
    await waitFor(() => expect(screen.queryByRole('list', { name: 'Sessions of the cell' })).not.toBeInTheDocument())
  })

  it('says over the calendar whose sessions are ringed, and shows every session again', async () => {
    renderPage(`/market-days?mark=${NIGHTLY.id}:range`)

    const calendar = await findPart('November 2026')
    expect(calendar).toHaveTextContent('Ringed: the one session of Kernel VWAP v6, range.')
    await userEvent.click(within(calendar).getByRole('button', { name: 'Show every session' }))
    expect(address().has('mark')).toBe(false)
    expect(calendar).toHaveTextContent(/Each session in the colour of its shape/)
  })

  it('lists many sessions twelve at a time, without a result where the cell counts only what was bought later', async () => {
    const columns = ['looked_quiet', 'looked_normal', 'looked_expansion']
    const days = Array.from({ length: 14 }, (_, index) => `2026-10-${String(index + 10).padStart(2, '0')}`)
    answered = marketDays({
      by: 'early_size',
      sessions: [...SESSIONS, ...days.map((day) => session(day, { results: { [NIGHTLY.id]: { percent: 9.9, trades: 1, wins: 1, partial: false } } }))],
      matrix: { ...MATRIX, columns, rows: MATRIX.rows.map((row) => ({ ...row, cells: columns.map((column) => cell(column, { n: 14, mean: 0.3, median: 0.3, up: 8, down: 6, days })) })) },
    })
    renderPage(`/market-days?by=early_size&mark=${NIGHTLY.id}:looked_quiet`)

    const listed = await screen.findByRole('list', { name: 'Sessions of the cell' })
    expect(within(listed).getAllByRole('listitem')).toHaveLength(12)
    expect(within(listed).getAllByRole('listitem')[0]).toHaveTextContent(/^23 Oct 2026$/)
    await userEvent.click(screen.getByRole('button', { name: /Show all 14/ }))
    expect(within(listed).getAllByRole('listitem')).toHaveLength(14)
  })

  it('says what its marks are in one row, whose each letter is, and how to read a session on demand', async () => {
    renderPage()

    const marks = await screen.findByRole('list', { name: 'What the marks are' })
    expect(within(marks).getAllByRole('listitem').map((item) => item.textContent)).toEqual([
      expect.stringContaining('Trend up (1)'), expect.stringContaining('Trend down (1)'), expect.stringContaining('Reversal (1)'),
      expect.stringContaining('Range (1)'), expect.stringContaining('Mixed (0)'), 'No type', 'US release', 'Noted',
      'AKernel VWAP v6', 'BKernel VWAP v5',
    ])
    const [calendar] = screen.getAllByText('How to read this')
    expect(calendar.closest('details')).not.toHaveAttribute('open')
    expect(calendar.closest('details')).toHaveTextContent(/A size is written when it is not normal/)
  })

  it("shows a live rule's real trades and days on paper as rows of their own, and leaves them out when asked", async () => {
    const own = (id: string, name: string) => ({
      configuration: id, name, n: 3, mean: 0.4,
      cells: MATRIX.columns.map((column) => cell(column, column === 'trend_up' ? { n: 3, mean: 0.4, median: 0.3, up: 2, down: 1, days: ['2026-11-02'] } : {})),
    })
    answered = marketDays({
      rules: [REAL, PAPER],
      matrix: { ...MATRIX, rows: [own(REAL.id, REAL.name), own(PAPER.id, PAPER.name), ...MATRIX.rows] },
      outside: { ...marketDays().outside, [REAL.id]: 0, [PAPER.id]: 0 },
    })
    renderPage()

    const table = await screen.findByRole('table', { name: 'Configurations by shape' })
    const rows = within(table).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(4)
    // Its rows come first, lettered R and P, and lead to the rule; the configurations keep A and B.
    expect(within(rows[0]).getByRole('rowheader')).toHaveTextContent(/^R\s*Kernel VWAP R60, real trades/)
    expect(within(rows[0]).getByRole('link', { name: REAL.name })).toHaveAttribute('href', `/ta/signals/${RULE}`)
    expect(within(rows[1]).getByRole('rowheader')).toHaveTextContent(/^P\s*Kernel VWAP R60, on paper\s*Older code/)
    expect(within(rows[2]).getByRole('rowheader')).toHaveTextContent(/^A\s*Kernel VWAP v6/)
    expect(screen.getByText(/A live rule's own results are in each session's hint and in the table · R Kernel VWAP R60, real trades · P Kernel VWAP R60, on paper/)).toBeInTheDocument()
    expect(asked[0].path).toBe('/api/market-days?by=shape')

    const shown = screen.getByRole('switch', { name: /Real trades and paper days/ })
    expect(shown).toBeChecked()
    answered = marketDays({ rules: [REAL, PAPER], real: false })
    await userEvent.click(shown)
    expect(address().get('real')).toBe('hide')
    await waitFor(() => expect(asked.some((request) => request.path === '/api/market-days?by=shape&real=false')).toBe(true))
    // Still offered, to bring them back.
    await waitFor(() => expect(screen.getByRole('switch', { name: /Real trades and paper days/ })).not.toBeChecked())
    expect(within(screen.getByRole('table', { name: 'Configurations by shape' })).getAllByRole('row').slice(1)).toHaveLength(2)
  })

  it('offers no such switch while no rule is live', async () => {
    renderPage()

    await screen.findByRole('table', { name: 'Configurations by shape' })
    expect(screen.queryByRole('switch', { name: /Real trades and paper days/ })).not.toBeInTheDocument()
  })

  it("ranks a live rule's real trades and its day on paper with the configurations, each leading to the rule's day", async () => {
    answered = marketDays({ rules: [REAL, PAPER] })
    const first = marketDay().ranking.day[0]
    detail = marketDay({
      ranking: {
        day: [
          { ...first, configuration: REAL.id, name: REAL.name, kind: 'real', rule: RULE, run: null, percent: 2.1, best: true },
          { ...first, configuration: PAPER.id, name: PAPER.name, kind: 'paper', rule: RULE, run: 'paper-run', percent: 1.6, rank: 2, best: false, stale: true },
          { ...first, rank: 3, best: false },
        ],
        us: [],
      },
    })
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    const ranking = await within(panel).findByRole('table', { name: 'How the configurations did on this session' })
    const [real, paper, run] = within(ranking).getAllByRole('row').slice(1)
    expect(within(real).getByText('R')).toBeInTheDocument()
    expect(within(real).getByRole('link', { name: REAL.name })).toHaveAttribute('href', `/ta/signals/${RULE}`)
    expect(within(real).getByRole('link', { name: 'Real, paper and backtest' })).toHaveAttribute('href', `/ta/signals/${RULE}/live/2026-11-02`)
    expect(within(paper).getByText('P')).toBeInTheDocument()
    expect(within(paper).getByText('Older code')).toBeInTheDocument()
    expect(within(run).getByRole('link', { name: 'Its day' })).toHaveAttribute('href', `/backtests/${NIGHTLY.run}/days/2026-11-02`)
  })

  it('sets the configurations against another kind of day when asked', async () => {
    renderPage()

    const view = await screen.findByRole('combobox', { name: 'Set against' })
    // Every view, by when what it reads is known.
    expect(within(view).getAllByRole('group').map((group) => group.getAttribute('label'))).toEqual([
      'Known once the session is over',
      'Known by the open',
      'Known an hour in',
    ])
    expect(within(view).getAllByRole('option')).toHaveLength(8)
    await userEvent.selectOptions(view, 'Opening gap')
    expect(address().get('by')).toBe('gap')
    await waitFor(() => expect(asked.some((request) => request.path === '/api/market-days?by=gap')).toBe(true))
  })

  it('sets them against what a session looked like an hour in, counting only what was bought after it', async () => {
    const columns = ['looked_quiet', 'looked_normal', 'looked_expansion']
    answered = marketDays({
      by: 'early_size',
      matrix: { ...MATRIX, columns, rows: MATRIX.rows.map((row) => ({ ...row, cells: columns.map((column) => cell(column, { n: 2, mean: 0.3, median: 0.3, up: 1, down: 1 })) })) },
    })
    renderPage('/market-days?by=early_size')

    const table = await screen.findByRole('table', { name: 'Configurations by size after its first hour' })
    expect(within(table).getByRole('columnheader', { name: 'Looked like an expansion' })).toBeInTheDocument()
    expect(asked[0].path).toBe('/api/market-days?by=early_size')
    expect(screen.getByText(/a cell counts only the trades bought after that hour/)).toBeInTheDocument()
    expect(screen.getByText(/The look is read 60 minutes into the window/)).toBeInTheDocument()
    expect(screen.getByText(/its trades bought in\s+the window after its first 60 minutes, compounded/)).toBeInTheDocument()
  })

  it('chooses the window of the session in a row, and from a list on a phone, whose edge the row runs past', async () => {
    renderPage()
    expect(await screen.findByRole('radiogroup', { name: 'Window of the session' })).toBeInTheDocument()
    cleanup()

    stubPhone()
    renderPage()
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Window of the session' }), 'US session')
    expect(screen.queryByRole('radiogroup', { name: 'Window of the session' })).not.toBeInTheDocument()
    expect(address().get('window')).toBe('us')
    await waitFor(() => expect(asked.some((request) => request.path === '/api/market-days?window=us&by=shape')).toBe(true))
  })

  it('keeps the sessions with or without a release, of the kinds chosen, in the address', async () => {
    renderPage()

    await userEvent.click(await screen.findByRole('radio', { name: 'With' }))
    expect(address().get('releases')).toBe('with')
    await waitFor(() => expect(asked.some((request) => request.path === '/api/market-days?by=shape&releases=with')).toBe(true))
  })

  it('asks for the kinds of release the address names, and dims the sessions the filter leaves out', async () => {
    answered = marketDays({
      releases: 'with',
      release_kinds: ['FOMC', 'PPI'],
      sessions: SESSIONS.map((each) => ({ ...each, matches: each.status === 'typed' && each.release === 'with' })),
    })
    renderPage('/market-days?releases=with&kinds=FOMC&kinds=PPI')

    const monday = await screen.findByRole('link', { name: /^Monday 2 November 2026/ })
    expect(asked[0].path).toBe('/api/market-days?by=shape&releases=with&kinds=FOMC&kinds=PPI')
    expect(monday).toHaveClass('opacity-35')
    expect(screen.getByRole('link', { name: /^Wednesday 4 November 2026/ })).not.toHaveClass('opacity-35')
    expect(screen.getByRole('radio', { name: 'With' })).toBeChecked()
    expect(screen.getByText(/typed sessions, held to the sessions the filters keep\./)).toBeInTheDocument()
  })

  it('says by release where each cell’s releases fell, which sessions are not known, and which run kept away', async () => {
    const columns = ['with_release', 'without_release']
    answered = marketDays({
      by: 'release',
      configurations: [{ ...NIGHTLY, avoids_releases: true }, OTHER],
      sessions: [...SESSIONS.slice(0, 4), session('2026-10-16', { release: null })],
      matrix: {
        ...MATRIX, columns,
        rows: MATRIX.rows.map((row) => ({
          ...row,
          cells: [cell('with_release', { n: 1, mean: -0.4, median: -0.4, up: 0, down: 1, days: ['2026-11-04'] }), cell('without_release', { n: 3, mean: 0.2, median: 0.1, up: 2, down: 1 })],
        })),
      },
    })
    renderPage('/market-days?by=release')

    const table = await screen.findByRole('table', { name: 'Configurations by with or without a release' })
    const [first] = within(table).getAllByRole('row').slice(1)
    expect(within(first).getByText('Avoids releases')).toBeInTheDocument()
    expect(within(table).getAllByText('Avoids releases')).toHaveLength(1)
    expect(screen.getByText(/The releases that count: FOMC, CPI, NFP, PCE\./)).toHaveTextContent(
      '1 typed session is in no column: one of these kinds was not kept in the calendar yet on its day, so it is not known to be without. Kernel VWAP v6 kept its entries away from releases.',
    )
    // A release counts for its whole session: the cell's hint says where it fell.
    expect(within(first).getAllByRole('button')[0]).toHaveAccessibleDescription(
      /^Kernel VWAP v6, With a release: .* Its release: 1 inside the window\.$/,
    )
    expect(within(first).getAllByRole('button')[1]).toHaveAccessibleDescription(/median \+0\.10%\. Fewer than 5 sessions: too few to tell anything\.$/)
  })

  it('shows what a session under way looks like so far, in its dashed cell', async () => {
    answered = marketDays({
      sessions: [
        ...SESSIONS.slice(0, 4),
        session('2026-11-06', {
          weekday: 'Friday', status: 'in_progress', shape: null, direction: null, size: null, label: null, matches: false,
          look: { minutes: 60, shape: 'range', size: 'quiet', direction: 'up' },
        }),
      ],
    })
    renderPage()

    const friday = await screen.findByRole('link', { name: 'Friday 6 November 2026: In progress, range · quiet after 60 min' })
    expect(friday).toHaveClass('border-dashed')
    expect(within(friday).getByText('so far, 60 min')).toBeInTheDocument()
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
    expect(within(panel).getByText('2.64%')).toBeInTheDocument()
    expect(within(panel).getByText('Every figure of the window')).toBeInTheDocument()
  })

  it('reads the moments marked together with the chart', async () => {
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    const rows = within(await within(panel).findByRole('table', { name: 'The moments of the window' })).getAllByRole('row').slice(1)
    // In their order, on the market's clock: the high and the low at their price, the others at the first of their bar.
    const said = (row: HTMLElement) => {
      const [time, moment, price] = within(row).getAllByRole('cell')
      return [within(time).getByText(/^\d\d:\d\d$/).textContent, moment.textContent, price.textContent]
    }
    expect(rows.map(said)).toEqual([
      ['02:05', 'Low', '24,990.0'],
      ['03:00', 'End of the first hour', '25,060.0'],
      ['09:30', 'US open', '25,450.0'],
      ['10:00', 'ISM', '25,480.0'],
      ['15:20', 'High', '25,650.0'],
    ])
    expect(within(rows[3]).getByText('10:00').closest('[aria-describedby]')).toHaveAccessibleDescription('16:00 in Paris')

    await userEvent.hover(rows[3])
    expect(theChart().crosshair).toEqual({ price: 25481, time: Date.parse('2026-11-02T10:00:00Z') / 1000 })
    expect(rows.map((row) => row.hasAttribute('data-lit'))).toEqual([false, false, false, true, false])
    await userEvent.unhover(rows[3])
    expect(theChart().crosshair).toBeNull()
  })

  it('plays the window shown again, from its first bar to its last', async () => {
    answered = marketDays({ window: 'us' })
    renderPage('/market-days?day=2026-11-02&window=us')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    const playback = await within(panel).findByRole('group', { name: 'Playback' })
    const handle = within(playback).getByRole('slider')
    expect(handle).toHaveAttribute('min', String(Date.parse('2026-11-02T14:30:00Z')))
    expect(handle).toHaveAttribute('max', String(Date.parse('2026-11-02T20:59:00Z')))
    // On the market's clock, all of it shown: nothing plays by itself.
    expect(handle).toHaveAttribute('aria-valuetext', '15:59')
    expect(within(playback).getByRole('button', { name: 'Play' })).toBeInTheDocument()
  })

  it('goes to the sessions beside it by a link or a key, what was opened still open', async () => {
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    await userEvent.click(await within(panel).findByText('Every figure of the window'))
    await userEvent.click(within(panel).getByRole('radio', { name: '30 min' }))
    expect(within(panel).getByRole('link', { name: '← Session before' })).toHaveAttribute('rel', 'prev')

    await userEvent.keyboard('n')
    expect(address().get('day')).toBe('2026-11-03')
    expect(await screen.findByRole('dialog', { name: 'Tuesday 3 November 2026' })).toBeInTheDocument()
    // Its own content takes the place of the one before, which leaves.
    await waitFor(() => expect(within(panel).queryByText('ISM 10:00')).not.toBeInTheDocument())
    expect(within(panel).getByText('Every figure of the window').closest('details')).toHaveAttribute('open')
    expect(within(panel).getByRole('radio', { name: '30 min' })).toBeChecked()

    await userEvent.keyboard('p')
    expect(address().get('day')).toBe('2026-11-02')
    expect(await within(panel).findByText('ISM 10:00')).toBeInTheDocument()
  })

  it('goes from month to month by a key too', async () => {
    answered = marketDays({ first: '2026-10-16' })
    renderPage()

    await screen.findByRole('group', { name: 'Sessions of November 2026' })
    await userEvent.keyboard('p')
    expect(address().get('month')).toBe('2026-10')
    expect(screen.getByRole('group', { name: 'Sessions of October 2026' })).toBeInTheDocument()
    // The month left is out of reach at once.
    expect(screen.queryByRole('group', { name: 'Sessions of November 2026' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Later: November 2026' })).toHaveAttribute('rel', 'next')
  })

  it('says what the session looked like after its first minutes, with how such sessions ended and what a look is worth', async () => {
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    const section = (await within(panel).findByRole('heading', { name: 'After its first minutes, whole session' })).closest('section') as HTMLElement
    // Through the window shown, with the rows of the page.
    expect(asked.some((request) => request.path === `/api/market-days/days/2026-11-02/alike?asset=capital%2FUS100&window=day&configurations=${NIGHTLY.id}&configurations=${OTHER.id}`)).toBe(true)

    // The latest look first: an hour in.
    expect(within(section).getByText(/After 60 minutes: range · quiet\./)).toHaveTextContent('It ended trend up · expansion.')
    const [size, shape, direction] = within(within(section).getByRole('list')).getAllByRole('listitem')
    expect(size).toHaveTextContent('Of 9 other sessions that looked quiet, 7 ended quiet and 2 normal.')
    expect(within(size).getByText('Better than the usual')).toBeInTheDocument()
    expect(shape).toHaveTextContent('No better than the usual')
    expect(direction).toHaveTextContent('Too few to say what such a look is worth: 12 guesses so far, 30 needed.')
    expect(within(section).getByText(/Counted on 190 sessions with a type since 16 February 2026, 160 of them read on another provider/)).toHaveTextContent(
      'A look decides nothing: no rule reads it.',
    )

    await userEvent.click(within(section).getByRole('radio', { name: '30 min' }))
    expect(within(section).getByText(/After 30 minutes: mixed · normal\./)).toBeInTheDocument()
  })

  it('lists the sessions most like it, how close each stands, and says so when none is close', async () => {
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    const table = await within(panel).findByRole('table', { name: 'The sessions most like this one, by the whole session' })
    const [near, far] = within(table).getAllByRole('row').slice(1)
    expect(within(near).getByRole('link', { name: '20 October 2026' })).toHaveAttribute('href', '/market-days?day=2026-10-20&month=2026-10')
    expect(near).toHaveTextContent('Shares its size and its direction; differs by its opening gap.')
    expect(near).toHaveTextContent('Very alike')
    expect(near).toHaveTextContent('Trend up · Expansion')
    expect(near).toHaveTextContent('A +0.80%')
    expect(within(near).getByText('+0.80%').closest('[aria-describedby]')).toHaveAccessibleDescription('Kernel VWAP v6: +0.80% in 1 trade, 1 won')
    // A session read on the other index's prices is opened on that index, and no run tested it.
    expect(within(far).getByRole('link', { name: '8 September 2026' })).toHaveAttribute('href', '/market-days?day=2026-09-08&month=2026-09&asset=dukascopy%2Fus100')
    expect(within(far).getByText('Other prices')).toBeInTheDocument()
    expect(far).toHaveTextContent('Not tested')
    // Two twins: no row tested five, so no mean is given.
    expect(within(panel).queryByText(/^Over these/)).not.toBeInTheDocument()
    expect(within(panel).getByText(/an illustration,\s+never a sample/)).toBeInTheDocument()

    await userEvent.click(within(panel).getByRole('radio', { name: 'How it started' }))
    expect(within(panel).getByText(/^No close twin: the nearest of 150 sessions, 11 August 2026/)).toBeInTheDocument()
    expect(within(panel).getByText(/A result counts only the trades bought after them\./)).toBeInTheDocument()
    expect(within(panel).queryByRole('table', { name: /^The sessions most like this one/ })).not.toBeInTheDocument()
  })

  it('gives a mean over the twins only for a row that tested all five, and compares a session under way by its start', async () => {
    const five = ['2026-10-20', '2026-10-14', '2026-10-07', '2026-09-30', '2026-09-22'].map((day) => twin(day))
    alike = marketDayAlike({
      status: 'in_progress',
      early: [early(30, { final: null })],
      twins: {
        whole: { ...marketDayAlike().twins.whole, known: false, twins: [], nearest: null, compared: 0, means: {} },
        start: {
          way: 'start', minutes: 30, known: true, compared: 150, enough: true, twins: five, nearest: five[0],
          means: { [NIGHTLY.id]: { n: 5, mean: 0.8 }, [OTHER.id]: { n: 0, mean: null } },
        },
      },
    })
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    // No type yet: the way that can be compared is shown first.
    const table = await within(panel).findByRole('table', { name: 'The sessions most like this one, by how it started' })
    expect(within(table).getByRole('columnheader', { name: 'Results after 30 min' })).toBeInTheDocument()
    expect(within(table).getAllByRole('row')).toHaveLength(6)
    expect(within(panel).getByText('Over these 5: A +0.80% on average over the 5.')).toBeInTheDocument()
    expect(within(panel).getByText(/It is not over: how it ends is not known yet\./)).toBeInTheDocument()
  })

  it('says once that there are too few sessions to judge any look', async () => {
    const few = { guesses: 14, right: 9, usual_right: 9, better: 0, worse: 0, p: 1, least: 30, verdict: 'too_few' as const }
    alike = marketDayAlike({ early: [early(60, { skill: { size: few, shape: { ...few, guesses: 12 }, direction: few } })] })
    renderPage('/market-days?day=2026-11-02')

    const panel = await screen.findByRole('dialog', { name: 'Monday 2 November 2026' })
    const section = (await within(panel).findByRole('heading', { name: 'After its first minutes, whole session' })).closest('section') as HTMLElement
    expect(within(section).getAllByText(/^Too few to say what such a look is worth/)).toHaveLength(1)
    expect(within(section).getByText(/^Too few to say what such a look is worth: 14 guesses so far, 30 needed\./)).toHaveTextContent(
      'Until then these are counts to read, not a guess to lean on.',
    )
    expect(within(section).queryByText('Too few to say')).not.toBeInTheDocument()
    // One look: no choice of minutes.
    expect(within(section).queryByRole('radiogroup')).not.toBeInTheDocument()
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
