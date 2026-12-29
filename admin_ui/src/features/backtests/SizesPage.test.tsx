import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { RunSizes, SizesOffer } from '@/lib/types'
import { BASE, runSizes, sizeRow, sizeRun, sizesOffer } from '@/test/sizes'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { SizesPage } from './SizesPage'

let found: RunSizes
let offer: SizesOffer
let asked: { method: string; path: string; body: unknown }[]

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

beforeEach(() => {
  found = runSizes()
  offer = sizesOffer()
  asked = []
  vi.stubGlobal('fetch', vi.fn(async (path: string, options: { method?: string; body?: string } = {}) => {
    const method = options.method ?? 'GET'
    asked.push({ method, path, body: options.body ? JSON.parse(options.body) : null })
    const [route, search] = path.split('?')
    if (route === '/api/agent') return json({ enabled: true, pause: null, limits: {}, models: [] })
    if (route.endsWith('/sizes/offer')) {
      const named = new URLSearchParams(search).get('sizes')
      return json(named ? { ...offer, sizes: [offer.sizes[0], { ...offer.sizes[2], label: named, bars: { type: 'time', timeframe: named } }] } : offer)
    }
    if (route.endsWith('/sizes')) return method === 'POST' ? json({ runs: [sizeRun('20261102-120000-cccccc', 'R45', 'queued')] }, 202) : json(found)
    if (route === '/api/research/experiments') {
      return method === 'POST' ? json({ id: 'e9', family: 'bar-sizes' }, 201) : json({ experiments: [{ id: 'e1', title: 'Slower bars', family: 'bars', verdict: null }, { id: 'e2', title: 'Over', family: 'bars', verdict: 'rejected' }], lockbox: null, groups: [] })
    }
    if (route.startsWith('/api/backtests/')) return json({ ...sizeRun(route.split('/').at(-1)!, 'R60'), summary: { curve: [{ day: '2026-10-01', cumulative: 1 }, { day: '2026-10-22', cumulative: 2 }] } })
    throw new Error(`Unexpected request: ${method} ${path}`)
  }))
})

afterEach(() => vi.unstubAllGlobals())

function open() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <MemoryRouter initialEntries={[`/backtests/${BASE}/sizes`]}>
          <WithTrail>
            <SignedIn>
              <Routes>
                <Route path="/backtests/:runId/sizes" element={<SizesPage />} />
              </Routes>
            </SignedIn>
          </WithTrail>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

describe('a run on other bar sizes', () => {
  it('gives the edge before the results, and says what a size rests on', async () => {
    open()
    const table = await screen.findByRole('table', { name: 'The sizes side by side' })
    const headings = within(table).getAllByRole('columnheader').map((cell) => cell.textContent)
    expect(headings.indexOf('Edge of its entries')).toBeLessThan(headings.indexOf('All days'))
    const [, small, own] = within(table).getAllByRole('row')
    expect(within(small).getByText("Bars under the data's resolution")).toBeInTheDocument()
    expect(within(small).getByText('No edge')).toBeInTheDocument()
    expect(within(own).getByText('The run’s own')).toBeInTheDocument()
    expect(within(own).getByText('t 3.10 at 30 min, 97% of draws beaten')).toBeInTheDocument()
    expect(within(own).getByRole('link', { name: 'Passes' })).toHaveAttribute('href', `/backtests/${BASE}#verdict`)
  })

  it('says the best size chosen early, what it made later, and that it counts for no experiment', async () => {
    open()
    expect(await screen.findByText(/Of the 3 range sizes, R60 did best on the first 21 days: \+11\.00%.*a knife edge, most likely chance\./)).toBeInTheDocument()
    expect(screen.getByText(/of no open experiment/)).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'Their trades against those of R60' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('radio', { name: 'Session by session' }))
    expect(await screen.findByRole('table', { name: 'What each size made of each session' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /all 20/i })).toBeInTheDocument()
  })

  it('makes them once chosen, in the experiment chosen, with their cost said', async () => {
    found = runSizes({ sizes: [sizeRow('R60', 14.2)], compared: null, held: 1 })
    open()
    await userEvent.click(await screen.findByRole('button', { name: 'Try other sizes' }))
    const dialog = await screen.findByRole('dialog', { name: 'Try other bar sizes' })
    expect(await within(dialog).findByText(/half the size makes up to four times the bars/)).toBeInTheDocument()
    expect(within(dialog).getByRole('checkbox', { name: /^R60/ })).toBeDisabled()
    expect(within(dialog).getByRole('checkbox', { name: /^R5$/ })).toBeDisabled()
    expect(within(dialog).getByRole('button', { name: 'Run them' })).toBeDisabled()
    await userEvent.click(within(dialog).getByRole('checkbox', { name: /^R45/ }))
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Another size' }), '5m{Enter}')
    // Named, so ticked.
    expect(await within(dialog).findByRole('checkbox', { name: /^5 min/ })).toBeChecked()
    expect(within(dialog).getByText(/^2 runs, one after the other/)).toBeInTheDocument()
    expect(within(dialog).queryByRole('option', { name: 'Over' })).not.toBeInTheDocument()
    await userEvent.selectOptions(within(dialog).getByRole('combobox', { name: 'Count them in' }), 'Slower bars')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Run 2 sizes' }))
    await waitFor(() => expect(asked.find((one) => one.method === 'POST')).toMatchObject({ path: `/api/backtests/${BASE}/sizes`, body: { sizes: ['R45', '5'], experiment: 'e1' } }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('opens an experiment for them, then comes back with it chosen', async () => {
    found = runSizes({ sizes: [sizeRow('R60', 14.2)], compared: null, held: 1 })
    open()
    await userEvent.click(await screen.findByRole('button', { name: 'Try other sizes' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Open an experiment for them' }))
    const dialog = await screen.findByRole('dialog', { name: 'An experiment on bar sizes' })
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'The hypothesis' }), 'Its entries hold on slower bars.')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Open it' }))
    expect(await screen.findByRole('dialog', { name: 'Try other bar sizes' })).toBeInTheDocument()
    expect(asked.find((one) => one.method === 'POST')).toMatchObject({ path: '/api/research/experiments', body: { family: 'bar-sizes', motivated_by: [] } })
  })

  it('follows a size being made, and says why nothing can be asked on the lock box', async () => {
    found = runSizes({ sizes: [sizeRow('R60', 14.2), sizeRow('R45', 0, { figures: null, judged: null, run: sizeRun('20261102-120000-cccccc', 'R45', 'running') })], compared: null, held: 2 })
    offer = sizesOffer({ refused: 'This run holds days of the lock box (from 2026-10-20)' })
    open()
    expect(await screen.findByText('Its figures come once it is done.')).toBeInTheDocument()
    expect(screen.getByText('They are set side by side once two of them are done.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Try other sizes' }))
    expect(await screen.findByText('This run holds days of the lock box (from 2026-10-20).')).toBeInTheDocument()
  })
})
