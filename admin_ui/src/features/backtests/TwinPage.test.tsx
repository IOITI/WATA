import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import type { ReactElement } from 'react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { BacktestRun, RunTwins, TwinsBeside } from '@/lib/types'
import { run, RUN_ID } from '@/test/backtests'
import { SignedIn } from '@/test/session'
import { IN_PARTS, LIMIT_FILL, LIMITED, runTwins, TWIN_ID, twinFigures, twinRow, twinRun, twinsBeside } from '@/test/twins'
import { WithTrail } from '@/test/WithTrail'

import { TwinPage } from './TwinPage'
import { TwinsPanel } from './TwinsPanel'

let found: RunTwins
let beside: TwinsBeside | null
let asked: { method: string; path: string; body: unknown }[]

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

beforeEach(() => {
  found = runTwins()
  beside = twinsBeside()
  asked = []
  vi.stubGlobal('fetch', vi.fn(async (path: string, options: { method?: string; body?: string } = {}) => {
    const method = options.method ?? 'GET'
    asked.push({ method, path, body: options.body ? JSON.parse(options.body) : null })
    if (path === '/api/agent') return json({ enabled: true, pause: null, limits: {}, models: [] })
    if (path.endsWith('/twins')) return method === 'POST' ? json(twinRun(IN_PARTS), 202) : json(found)
    if (path.includes('/twins/')) return beside ? json(beside) : json({ detail: 'Unknown run' }, 404)
    if (path === '/api/research/experiments') {
      return method === 'POST'
        ? json({ id: 'e9', family: 'exits-two-parts' }, 201)
        : json({ experiments: [{ id: 'e1', title: 'Sell half early', family: 'exits', verdict: null }, { id: 'e2', title: 'Over', family: 'exits', verdict: 'rejected' }], lockbox: null, groups: [] })
    }
    throw new Error(`Unexpected request: ${method} ${path}`)
  }))
})

afterEach(() => vi.unstubAllGlobals())

function open(element: ReactElement, path = '/', at = '/') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <MemoryRouter initialEntries={[at]}>
          <WithTrail>
            <SignedIn>
              <Routes>
                <Route path={path} element={element} />
              </Routes>
            </SignedIn>
          </WithTrail>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

const page = () => open(<TwinPage />, '/backtests/:runId/twins/:twinId', `/backtests/${RUN_ID}/twins/${TWIN_ID}`)
const panel = (changes: Partial<BacktestRun> = {}) => open(<TwinsPanel run={run(changes)} />)
const post = () => asked.find((one) => one.method === 'POST' && one.path.endsWith('/twins'))?.body

describe('a run beside its twin', () => {
  it('sets the two side by side, and says where it helped and where it cost', async () => {
    page()
    const sides = await screen.findByRole('table', { name: 'The two runs side by side' })
    expect(within(sides).getAllByRole('row').slice(1).map((row) => within(row).getAllByRole('cell').slice(1).map((cell) => cell.textContent))).toEqual([
      ['+8.00%', '−6.20%', '26', '88%'],
      ['+5.00%', '−6.20%', '25', '88%'],
    ])
    expect(screen.getByText('It helped on 6, where the price came back: 3.20 points more each.')).toBeInTheDocument()
    expect(screen.getByText('It cost on 3, where the price went on: 3.10 points less each.')).toBeInTheDocument()
    expect(screen.getByText(/chance alone could make it/)).toBeInTheDocument()
    expect(screen.getByText(/WATA trades by neither of these rules/)).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'The moves after its entries, kept and left out' })).not.toBeInTheDocument()
  })

  it('gives the trades it changed most, each leading to its day in its own run', async () => {
    page()
    const table = await screen.findByRole('table', { name: 'Each trade in the two runs' })
    // One changed: the one made the same is left out, and that of after its day parted.
    expect(within(table).getAllByRole('row')).toHaveLength(2)
    expect(within(table).getAllByRole('link').map((link) => link.getAttribute('href'))).toEqual([
      `/backtests/${TWIN_ID}/days/2026-10-01?trade=1`, `/backtests/${RUN_ID}/days/2026-10-01?trade=2`,
    ])
    await userEvent.click(screen.getByRole('radio', { name: 'All, in time order' }))
    const all = within(screen.getByRole('table', { name: 'Each trade in the two runs' })).getAllByRole('row')
    expect(all).toHaveLength(4)
    expect(within(all[3]).getByText('No trade')).toBeInTheDocument()
    expect(within(all[3]).getAllByRole('cell').at(-1)).toHaveTextContent('—')
  })

  it('answers first what the entries a limit left out were worth, and says that its fill is a model', async () => {
    const moved = (signals: number, mean_bp: number) => ({ signals, mean_bp, hit_rate: 50 })
    beside = twinsBeside(LIMITED, {
      ...twinFigures({
        trades: { both: { trades: 20, points: 0.3, euros: 4 }, left_out: { trades: 5, percent: 2, euros: 9, won: 4, lost: 1 }, price: { trades: 20, less_percent: 0.2 }, after: twinFigures().trades.after },
        edge: { least: 5, horizons: [{ minutes: 5, kept: moved(20, 1), left_out: moved(8, 4) }, { minutes: 15, kept: moved(20, 1), left_out: moved(8, 6) }] },
      }),
      assumed: [LIMIT_FILL], other_rule: 'two_parts',
      rows: [twinRow('2026-10-01T14:00:00Z', null, { group: 'left_out', with: null })],
    })
    page()
    expect(await screen.findByText(/misses the better ones\.$/)).toBeInTheDocument()
    expect(screen.getByText('A limit order’s fill is a model')).toBeInTheDocument()
    expect(screen.getByText(/Exits in two parts are on in both: this says nothing of the two rules together/)).toBeInTheDocument()
    expect(within(screen.getByRole('table', { name: 'Each trade in the two runs' })).getByText('No trade')).toBeInTheDocument()
  })

  it('gives everything again without the days that gave the idea', async () => {
    const days = { ...twinFigures().days, days: 15, better_days: 6, worse_days: 4, mean_difference: 0.02 }
    beside = twinsBeside(IN_PARTS, { without_motivating: { left_out: ['2026-10-01', '2026-10-02', '2026-10-05'], ...twinFigures({ days }) } })
    page()
    await userEvent.click(await screen.findByRole('radio', { name: 'Without the 3 days that gave the idea' }))
    expect(screen.getByText('Of 15 sessions, 6 did better in two parts and 4 worse: +0.02% a session on average.')).toBeInTheDocument()
  })

  it('says that a twin that is gone is not there', async () => {
    beside = null
    page()
    expect(await screen.findAllByText('No such backtest')).not.toHaveLength(0)
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })
})

describe('what a run offers', () => {
  it('asks how far the first target is before it runs, the rest as a backtest has it', async () => {
    panel()
    await userEvent.click(await screen.findByRole('button', { name: 'Sell in two parts…' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('button', { name: 'Run it' })).toBeDisabled()
    expect(within(dialog).queryByRole('spinbutton', { name: /rest stop percent/ })).not.toBeInTheDocument()
    await userEvent.type(within(dialog).getByLabelText(/first target percent/), '4')
    await userEvent.selectOptions(within(dialog).getByLabelText('Count it in'), 'e1')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Run it' }))
    await waitFor(() => expect(post()).toEqual({ rule: 'two_parts', changes: { first_target_percent: 4, first_share_percent: 50, rest_stop: 'price_paid' }, experiment: 'e1' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('puts a limit on from the ask, and wants its percentage said', async () => {
    panel()
    await userEvent.click(await screen.findByRole('button', { name: 'Buy with a limit…' }))
    const dialog = await screen.findByRole('dialog')
    const reference = within(dialog).getByLabelText('limit reference')
    expect(within(reference).getAllByRole('option').map((option) => option.textContent)).toEqual(['From the ask when it is sent', 'From the ask the index says'])
    expect(within(dialog).getByText(/is a model/)).toBeInTheDocument()
    await userEvent.type(within(dialog).getByLabelText(/limit percent/), '0')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Run it' }))
    await waitFor(() => expect(post()).toEqual({
      rule: 'limit', experiment: null, changes: { limit_reference: 'ask', limit_percent: 0, limit_wait_seconds: 0, limit_unfilled: 'nothing', limit_paid: 'live' },
    }))
  })

  it('takes a rule off a run that has it, and pays its limit in full as its harsher case', async () => {
    found = runTwins({}, { limit: { on: true, harsher: true } })
    panel()
    await userEvent.click(await screen.findByRole('button', { name: 'Pay every fill at the limit' }))
    await waitFor(() => expect(post()).toEqual({ rule: 'limit', changes: { limit_paid: 'limit' }, experiment: null }))
    asked = []
    await userEvent.click(screen.getByRole('button', { name: 'Buy at the market' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Buy at the market' }))
    await waitFor(() => expect(post()).toEqual({ rule: 'limit', changes: {}, experiment: null }))
  })

  it('does not offer to take off what it was made with: the run it was made from is that one', async () => {
    found = runTwins({ of: run() }, { limit: { on: true, harsher: true } })
    panel({ switched_of: 'other', switched: LIMITED })
    expect(await screen.findByRole('button', { name: 'Pay every fill at the limit' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Buy at the market' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Read them side by side' })).toHaveAttribute('href', `/backtests/${RUN_ID}/twins/${RUN_ID}`)
  })

  it('lists its twins, the finished ones beside it', async () => {
    found = runTwins({ twins: [twinRun(IN_PARTS), twinRun(LIMITED, { id: '20261102-120000-eeeeee', status: { ...run().status, state: 'queued' } })] })
    panel()
    const list = await screen.findByRole('list', { name: 'Its twins' })
    expect(within(list).getAllByRole('link', { name: 'Side by side' }).map((link) => link.getAttribute('href'))).toEqual([`/backtests/${RUN_ID}/twins/${TWIN_ID}`])
    expect(within(list).getByText('Bought with a limit')).toBeInTheDocument()
  })
})
