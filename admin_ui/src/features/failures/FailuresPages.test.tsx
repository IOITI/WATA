import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { DayCauses, DayCauseWhole } from '@/lib/types'
import { causeRow, causesHead, CONFIGURATION, dayCause, dayCauses, LIVE_RULE } from '@/test/failures'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { CausePage } from './CausePage'
import { RecurringFailuresPage } from './RecurringFailuresPage'

let causes: DayCauses
let whole: DayCauseWhole
let agent: boolean
let refusal: { status: number; detail: string } | null
let asked: { method: string; path: string; body: unknown }[]

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

beforeEach(() => {
  causes = dayCauses()
  whole = dayCause()
  agent = true
  refusal = null
  asked = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, options: { method?: string; body?: string } = {}) => {
      const method = options.method ?? 'GET'
      asked.push({ method, path, body: options.body ? JSON.parse(options.body) : null })
      const [route] = path.split('?')
      if (route === '/api/agent') return json({ enabled: agent, pause: null, limits: {}, models: [] })
      if (refusal && method === (refusal.status === 404 ? 'GET' : 'POST')) return json({ detail: refusal.detail }, refusal.status)
      if (route === '/api/market-days/causes') return json(causes)
      if (route === '/api/market-days/causes/stop_tight') return json(whole)
      if (route === '/api/research/experiments' && method === 'GET') return json({ experiments: [], lockbox: null, groups: [] })
      if (route === '/api/research/experiments') return json({ id: 'e2', family: 'cross-stop' }, 201)
      if (route === '/api/agent/queue') return json({ id: 'q1' }, 201)
      throw new Error(`Unexpected request: ${method} ${path}`)
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function open(address: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[address]}>
        <WithTrail>
          <SignedIn>
            <Routes>
              <Route path="/recurring-failures" element={<RecurringFailuresPage />} />
              <Route path="/recurring-failures/:cause" element={<CausePage />} />
            </Routes>
          </SignedIn>
        </WithTrail>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const sent = (path: string) => asked.filter((one) => one.path.startsWith(path) && one.method === 'POST').map((one) => one.body)

describe('Recurring failures', () => {
  it('says how many losing sessions have a note before it counts any cause', async () => {
    open('/recurring-failures')
    const said = await screen.findByText('14 of the 22 losing sessions have a note; 5 of the 6 winning ones.')
    const table = screen.getByRole('table', { name: 'The causes noted' })
    expect(said.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getByText(/never add two rows/)).toBeInTheDocument()
  })

  it('gives each cause out of the sessions noted, and leads to its page with the strategy kept', async () => {
    open('/recurring-failures?period=2026-11-02..2026-12-11')
    const table = await screen.findByRole('table', { name: 'The causes noted' })
    const row = within(table).getByRole('row', { name: /Stop too tight/ })
    expect(within(row).getByText('6 of 20')).toBeInTheDocument()
    expect(within(row).getByText('5 of 14')).toBeInTheDocument()
    expect(within(row).getByText('Recurring')).toBeInTheDocument()
    expect(within(row).getByText('Still there')).toBeInTheDocument()
    expect(within(row).getByRole('link', { name: 'Stop too tight' })).toHaveAttribute(
      'href', '/recurring-failures/stop_tight?strategy=rule%3A0123456789ab&period=2026-11-02..2026-12-11',
    )
    expect(within(table).getByRole('row', { name: /US release/ })).toHaveTextContent('Not recurring')
    expect(asked.find((one) => one.path.includes('/causes'))?.path).toBe('/api/market-days/causes?from=2026-11-02&to=2026-12-11')
  })

  it('sets apart a cause that only the figures show', async () => {
    open('/recurring-failures')
    expect(await screen.findByText('Seen in the figures, noted by nobody')).toBeInTheDocument()
    expect(screen.getByText(/Three losses in a row or more: 4 of 29 sessions/)).toBeInTheDocument()
  })

  it('opens the task that notes past sessions filled in, and offers none while the agent is off', async () => {
    const { unmount } = open('/recurring-failures')
    expect(await screen.findByRole('link', { name: 'Have them noted' })).toHaveAttribute('href', '/agent?note=rule%3A0123456789ab#new-task')
    unmount()
    agent = false
    open('/recurring-failures')
    await screen.findByRole('table', { name: 'The causes noted' })
    expect(screen.queryByRole('link', { name: 'Have them noted' })).not.toBeInTheDocument()
  })

  it('asks for another strategy once it is chosen', async () => {
    open('/recurring-failures')
    await userEvent.click(await screen.findByRole('combobox', { name: 'Strategy' }))
    await userEvent.click(await screen.findByRole('option', { name: /Cross, 60 ticks/ }))
    await waitFor(() => expect(asked.at(-1)?.path).toBe('/api/market-days/causes?strategy=configuration%3Ac0123456789a'))
    expect(CONFIGURATION.strategy).toBe('configuration:c0123456789a')
  })

  it('says why nothing counts yet', async () => {
    causes = dayCauses({ rows: [causeRow({ sessions: 0, noted: 0, measured: null })], unnamed: { notes: 39, days: ['2026-11-02'] } })
    open('/recurring-failures')
    expect(await screen.findByText('No session of it has a note that counts')).toBeInTheDocument()
    expect(screen.getByText(/39 notes on 1 day name no strategy/)).toBeInTheDocument()
  })

  it('has a page for a strategy that is not there', async () => {
    refusal = { status: 404, detail: 'No such signal rule' }
    open('/recurring-failures?strategy=rule:ffffffffffff')
    expect(await screen.findByRole('heading', { name: 'No such cause' })).toBeInTheDocument()
  })
})

describe('A cause', () => {
  const page = '/recurring-failures/stop_tight?strategy=rule:0123456789ab'

  it('lists its sessions with their notes, their result and the linked backtest’s', async () => {
    open(page)
    expect(await screen.findByRole('heading', { level: 1, name: 'Stop too tight' })).toBeInTheDocument()
    expect(await screen.findByText('6 of 20 sessions')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Monday/ })).toHaveAttribute('href', '/market-days?day=2026-11-09&month=2026-11')
    expect(screen.getAllByText(/Two longs stopped within a point/)).toHaveLength(2)
    expect(screen.getAllByRole('link', { name: 'Real trades' })[0]).toHaveAttribute('href', `/ta/signals/${LIVE_RULE.id}/live/2026-11-24`)
    expect(screen.getAllByText(/its backtest:/)).toHaveLength(2)
  })

  it('shows every session week by week, each saying what it is', async () => {
    open(`${page}&view=calendar`)
    const table = await screen.findByRole('table', { name: 'Its sessions, week by week' })
    expect(within(table).getAllByRole('row')).toHaveLength(3)
    expect(within(table).getAllByRole('link', { name: /Noted for it/ })).toHaveLength(2)
    expect(within(table).getByRole('link', { name: /no trade. Nobody noted it/ })).toBeInTheDocument()
  })

  it('gives counts before and after each change, by kind of session, and what was tried', async () => {
    open(page)
    expect(await screen.findByText(/Noted on 4 of 12 sessions before, on 2 of 8 since\. Still there\./)).toBeInTheDocument()
    expect(within(screen.getByRole('table', { name: 'Noted, by shape' })).getByRole('row', { name: /Trend up/ })).toHaveTextContent('3 of 6')
    const tried = within(screen.getByRole('table', { name: 'The experiments on it' }))
    expect(tried.getByText('2 of 7')).toBeInTheDocument()
    expect(tried.getByText('Rejected')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Its run again, changed' })).toHaveAttribute('href', '/backtests/new?again=20261110-080000-abcdef')
    expect(screen.getByRole('link', { name: 'Its run with it and without' })).toHaveAttribute('href', '/backtests/20261110-080000-abcdef#twins')
  })

  it('opens an experiment that names the cause, the strategy and the noted days', async () => {
    open(page)
    await userEvent.click(await screen.findByRole('button', { name: 'Open an experiment on it' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByLabelText('The days it came from')).toHaveValue('2026-11-09, 2026-11-24')
    expect(dialog.getByRole('button', { name: 'Open it' })).toBeDisabled()
    await userEvent.type(dialog.getByLabelText('Title'), 'A wider stop')
    await userEvent.type(dialog.getByLabelText('The hypothesis'), 'It loses less on expansions')
    await userEvent.type(dialog.getByLabelText('Family of ideas'), 'cross-stop')
    await userEvent.click(dialog.getByRole('button', { name: 'Open it' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(sent('/api/research/experiments')).toEqual([
      {
        title: 'A wider stop', hypothesis: 'It loses less on expansions', family: 'cross-stop',
        motivated_by: ['2026-11-09', '2026-11-24'], cause: 'stop_tight', about: LIVE_RULE.strategy, new_family: false,
      },
    ])
  })

  it('keeps what was written when the experiment is refused, and says why', async () => {
    refusal = { status: 409, detail: 'The family “cross-stops” is close to “cross-stop”' }
    open(page)
    await userEvent.click(await screen.findByRole('button', { name: 'Open an experiment on it' }))
    const dialog = within(await screen.findByRole('dialog'))
    await userEvent.type(dialog.getByLabelText('Title'), 'A')
    await userEvent.type(dialog.getByLabelText('The hypothesis'), 'B')
    await userEvent.type(dialog.getByLabelText('Family of ideas'), 'cross-stops')
    await userEvent.click(dialog.getByRole('button', { name: 'Open it' }))
    expect(await dialog.findByText(/is close to “cross-stop”/)).toBeInTheDocument()
    expect(dialog.getByLabelText('Family of ideas')).toHaveValue('cross-stops')
    await userEvent.click(dialog.getByRole('checkbox', { name: /A family of its own/ }))
    refusal = null
    await userEvent.click(dialog.getByRole('button', { name: 'Open it' }))
    await waitFor(() => expect(sent('/api/research/experiments').at(-1)).toMatchObject({ new_family: true }))
  })

  it('files a hypothesis with the days and the counts it comes from', async () => {
    open(page)
    await userEvent.click(await screen.findByRole('button', { name: 'Add to the research queue' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByLabelText<HTMLTextAreaElement>('What it comes from (optional)').value).toContain('noted on 6 of the 20 sessions')
    expect(dialog.getByLabelText('The days it came from (optional)')).toHaveValue('2026-11-09, 2026-11-24')
  })

  it('offers nothing to correct in what worked', async () => {
    whole = dayCause({ cause: 'worked', row: causeRow({ cause: 'worked', recurring: false }), tests: [] })
    vi.mocked(fetch).mockImplementation(async (path) => {
      const [route] = String(path).split('?')
      return route === '/api/agent' ? json({ enabled: false }) : json(whole)
    })
    open('/recurring-failures/worked')
    expect(await screen.findByText('It names no failure, so nothing is to be tested against it.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Open an experiment on it' })).not.toBeInTheDocument()
  })

  it('has a page for a cause that is none, without asking for it', () => {
    open('/recurring-failures/nothing')
    expect(screen.getByRole('heading', { name: 'No such cause' })).toBeInTheDocument()
    expect(asked.filter((one) => one.path.includes('causes'))).toEqual([])
  })

  it('says what is left out of the counts', async () => {
    whole = dayCause({ ...causesHead({ lockbox: 2 }) })
    open(page)
    expect(await screen.findByText(/2 sessions in the lock box are left out/)).toBeInTheDocument()
  })
})
