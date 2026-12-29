import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Partners, PortfolioListed, PortfolioWhole } from '@/lib/types'
import { CROSS, FADE, partners, PORTFOLIO, portfolioKept, portfolioRead, portfolioWhole, standing } from '@/test/portfolios'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { PartnersPage } from './PartnersPage'
import { PortfolioPage } from './PortfolioPage'
import { PortfoliosPage } from './PortfoliosPage'
import { TryPortfolioPage } from './TryPortfolioPage'

let whole: PortfolioWhole
let unreadable: { status: number; detail: string } | null
let listed: PortfolioListed[]
let found: Partners
let asked: { method: string; path: string; body: unknown }[]

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const latest = { status: { state: 'done' }, from: '2026-10-19', to: '2026-11-27' }
const sent = (method: string) => asked.find((one) => one.method === method)

beforeEach(() => {
  whole = portfolioWhole()
  unreadable = null
  found = partners()
  listed = [{ ...portfolioKept(), headline: { sessions: 30, first: '2026-10-19', last: '2026-11-27', portfolio: standing(12.4), best: CROSS, alone: standing(14.9) }, names: ['Cross', 'Fade'], why_not: null }]
  asked = []
  vi.stubGlobal('fetch', vi.fn(async (path: string, options: { method?: string; body?: string } = {}) => {
    const method = options.method ?? 'GET'
    asked.push({ method, path, body: options.body ? JSON.parse(options.body) : null })
    const [route] = path.split('?')
    if (route === '/api/agent') return json({ enabled: true, pause: null, limits: {}, models: [] })
    if (route.startsWith('/api/agent/verdicts')) return json({ items: {} })
    if (route === '/api/agent/queue') return json({ id: 'q0123abcd', revision: 'r' }, 201)
    if (route === '/api/research/experiments') return json({ experiments: [{ id: 'e1', title: 'Two at once', family: 'portfolios', verdict: null }], lockbox: null })
    if (route === '/api/backtests/configurations') {
      return json({ items: [{ id: CROSS, name: 'Cross', kind: 'run', latest }, { id: FADE, name: 'Fade', kind: 'run', latest }, { id: 'cccccccccccc', name: 'Breakout', kind: 'run', latest }] })
    }
    if (route === '/api/portfolios/try') return json(portfolioRead())
    if (route === '/api/portfolios/partners') return json(found)
    if (route === '/api/portfolios') return method === 'POST' ? json(portfolioKept(), 201) : json({ revision: 'r7', portfolios: listed, most: 100 })
    if (route === `/api/portfolios/${PORTFOLIO}`) {
      if (method === 'DELETE') return json({ removed: PORTFOLIO })
      if (unreadable) return json({ detail: unreadable.detail }, unreadable.status)
      return json(whole)
    }
    throw new Error(`Unexpected request: ${method} ${path}`)
  }))
})

afterEach(() => vi.unstubAllGlobals())

function open(address: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const shown = (page: React.ReactNode) => <WithTrail><SignedIn>{page}</SignedIn></WithTrail>
  const router = createMemoryRouter([
    { path: '/backtests/portfolios', element: shown(<PortfoliosPage />) },
    { path: '/backtests/portfolios/try', element: shown(<TryPortfolioPage />) },
    { path: '/backtests/portfolios/partners', element: shown(<PartnersPage />) },
    { path: '/backtests/portfolios/:portfolioId', element: shown(<PortfolioPage />) },
  ], { initialEntries: [address] })
  render(<QueryClientProvider client={client}><ToastProvider><RouterProvider router={router} /></ToastProvider></QueryClientProvider>)
  return router
}

describe('the portfolios kept', () => {
  it('sets each beside its best member alone, and says why one cannot be read', async () => {
    listed.push({ ...portfolioKept({ id: 'p9999abcd', name: 'Orphan', made_by: 'claude' }), headline: null, why_not: 'No configuration bbbbbbbbbbbb' })
    open('/backtests/portfolios')
    const row = (await screen.findByRole('link', { name: 'Cross and fade' })).closest('tr')!
    expect(row).toHaveTextContent('+12.40%')
    expect(row).toHaveTextContent('+14.90%')
    const orphan = screen.getByRole('link', { name: 'Orphan' }).closest('tr')!
    expect(within(orphan).getByText('Cannot be read')).toBeInTheDocument()
    expect(screen.getByText(/WATA trades one strategy an index, and nothing here trades/)).toBeInTheDocument()
  })
})

describe('a portfolio', () => {
  const page = `/backtests/portfolios/${PORTFOLIO}`

  it('says whether it can be believed before what it made, each member alone beside it', async () => {
    open(page)
    const table = await screen.findByRole('table', { name: 'Together, and each alone' })
    const [, together, cross] = within(table).getAllByRole('row')
    expect(together).toHaveTextContent('Together')
    expect(within(cross).getByText('Best alone')).toBeInTheDocument()
    expect(within(cross).getByRole('link', { name: 'Passes its checks' })).toHaveAttribute('href', '/backtests/20261201-090000-aaaaaa#verdict')
    const headings = screen.getAllByRole('heading').map((heading) => heading.textContent)
    expect(headings.indexOf('Can it be believed?')).toBeLessThan(headings.indexOf('Together, and each alone'))
    expect(screen.getByText(/Of the 14 sessions Cross lost, Fade won 9/)).toBeInTheDocument()
  })

  it('changes its account at the revision read, never its members', async () => {
    open(page)
    await userEvent.click(await screen.findByRole('button', { name: 'Its account' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Its account' }))
    const loss = dialog.getByRole('spinbutton', { name: /loss limit/ })
    await userEvent.type(loss, '2')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(sent('PATCH')).toMatchObject({ path: `/api/portfolios/${PORTFOLIO}`, body: { revision: 'r1', capital: 1000, limits: { loss_percent: 2, target_percent: null } } }))
  })

  it('is removed, its runs staying', async () => {
    const router = open(page)
    await userEvent.click(await screen.findByRole('button', { name: 'Remove' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Remove it' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/backtests/portfolios'))
    expect(sent('DELETE')?.path).toBe(`/api/portfolios/${PORTFOLIO}?revision=r1`)
  })

  it('can still be removed once one of its configurations is gone', async () => {
    unreadable = { status: 409, detail: 'No configuration bbbbbbbbbbbb: this portfolio can no longer be read' }
    open(page)
    expect(await screen.findByText(/can no longer be read/)).toBeInTheDocument()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Remove it' }))
    await waitFor(() => expect(sent('DELETE')?.path).toBe(`/api/portfolios/${PORTFOLIO}?revision=r7`))
  })

  it('shows the 404 for one that is not there', async () => {
    unreadable = { status: 404, detail: 'No portfolio p0123abcd' }
    open(page)
    expect(await screen.findByRole('heading', { name: 'No such portfolio' })).toBeInTheDocument()
  })
})

describe('trying one', () => {
  it('reads nothing before two configurations are chosen', async () => {
    open('/backtests/portfolios/try')
    expect(await screen.findByText('Choose 2 configurations at least.')).toBeInTheDocument()
    expect(asked.some((one) => one.path.startsWith('/api/portfolios/try'))).toBe(false)
  })

  it('keeps what is tried in the address, and keeps it in the experiment chosen', async () => {
    const router = open(`/backtests/portfolios/try?members=${CROSS}:50,${FADE}:50&screened=7`)
    const share = await screen.findByRole('spinbutton', { name: 'Share of Fade' })
    await userEvent.clear(share)
    await userEvent.type(share, '25')
    await waitFor(() => expect(router.state.location.search).toContain(encodeURIComponent(`${FADE}:25`)))
    expect(await screen.findByText(/of the account shared out/)).toHaveTextContent('25% of the account stays in cash')
    await waitFor(() => expect(asked.some((one) => decodeURIComponent(one.path).includes(`${FADE}:25`))).toBe(true))
    await userEvent.click(await screen.findByRole('button', { name: 'Keep it' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Keep this portfolio' }))
    expect(dialog.getByRole('textbox', { name: 'Name' })).toHaveValue('Cross + Fade')
    expect(dialog.getByText(/7 of them, as many as the candidates/)).toBeInTheDocument()
    await dialog.findByRole('option', { name: 'Two at once' })
    await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Count it in' }), 'Two at once')
    await userEvent.click(dialog.getByRole('button', { name: 'Keep it' }))
    await waitFor(() => expect(router.state.location.pathname).toBe(`/backtests/portfolios/${PORTFOLIO}`))
    expect(sent('POST')?.body).toMatchObject({ name: 'Cross + Fade', members: [{ configuration: CROSS, share: 50 }, { configuration: FADE, share: 25 }], experiment: 'e1', screened: 7 })
  })

  it('refuses shares over the whole account', async () => {
    open(`/backtests/portfolios/try?members=${CROSS}:80,${FADE}:40`)
    expect((await screen.findAllByText(/come to 120%: over the whole account/)).length).toBeGreaterThan(0)
    expect(asked.some((one) => one.path.startsWith('/api/portfolios/try'))).toBe(false)
  })
})

describe('partners', () => {
  it('sets the later sessions beside those that ranked, and leaves a pair to the queue', async () => {
    open(`/backtests/portfolios/partners?base=${CROSS}`)
    const table = await screen.findByRole('table', { name: 'The candidates, the best first' })
    const [, fade, breakout] = within(table).getAllByRole('row')
    expect(within(fade).getByText('Held later')).toBeInTheDocument()
    expect(within(breakout).getByText('Did not hold')).toBeInTheDocument()
    expect(within(fade).getByRole('link', { name: 'Try the two' })).toHaveAttribute('href', expect.stringMatching(/portfolios\/try\?members=.*screened=7/))
    expect(within(screen.getByRole('table', { name: 'Which sessions somebody wins' })).getByText(/^Nobody/)).toBeInTheDocument()
    await userEvent.click(within(fade).getByRole('button', { name: 'Add to the queue' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByDisplayValue('Fade beside Cross')).toBeInTheDocument()
  })

  it('says when nobody makes anything of those sessions', async () => {
    found = partners({ nobody: true, on: { cause: true, sessions: 6, earlier: 6, hypothesis_only: true, too_few: false } })
    open('/backtests/portfolios/partners?about=rule%3A0123456789ab&cause=whipsaw')
    expect(await screen.findByText('Nobody makes anything of those sessions')).toBeInTheDocument()
    expect(screen.getByText(/a hypothesis, and proves nothing/)).toBeInTheDocument()
  })
})
