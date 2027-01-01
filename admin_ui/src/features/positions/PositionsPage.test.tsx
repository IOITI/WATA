import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { RouterRoot } from 'ioiti-ui/react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { Position, Session } from '@/lib/types'
import { exits } from '@/test/exits'

import { PositionsPage } from './PositionsPage'

const SESSION = { authenticated: true, version: '0.14.0', timezone: 'Europe/Paris', actions_enabled: false } as Session

/** Sixty-four closed positions and two open ones, the latest first: a long on three of four. */
const POSITIONS: Position[] = Array.from({ length: 66 }, (_, index) => {
  const open = index < 2
  const hour = String(index % 24).padStart(2, '0')
  return {
    position_id: String(5100 - index),
    action: index % 4 === 0 ? 'short' : 'long',
    position_status: open ? 'Open' : 'Closed',
    position_kind: 'main',
    position_amount: 100 + index,
    position_open_price: 9,
    position_close_price: open ? null : 9.2,
    position_profit_loss: open ? null : index - 30,
    position_total_performance_percent: open ? null : (index - 30) / 10,
    position_max_performance_percent: 3,
    position_close_reason: open ? null : 'Performance (Trailing Stop)',
    execution_time_open: `2026-10-${String(28 - Math.floor(index / 3)).padStart(2, '0')}T${hour}:00:00Z`,
    execution_time_close: open ? null : `2026-10-${String(28 - Math.floor(index / 3)).padStart(2, '0')}T${hour}:30:00Z`,
    order_id: String(7100 - index),
    related_order_id: [],
    instrument_name: `TURBO ${index % 4 === 0 ? 'SHORT' : 'LONG'} NASDAQ-100 KO ${24000 + 10 * index} SG`,
    instrument_symbol: `SG-NDX-${index}`,
    instrument_currency: 'EUR',
    exits: open ? exits() : undefined,
  } as unknown as Position
})

let asked: URLSearchParams[] = []

/** The server, made up: it searches, filters, sorts and pages as the real one. */
function serve() {
  asked = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      const url = new URL(path, 'http://admin.test')
      if (/^\/api\/positions\/\d+\/chart$/.test(url.pathname)) {
        return new Response(JSON.stringify({ turbo: null, index: null, day: null, signal: null }), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      if (url.pathname !== '/api/positions') throw new Error(`Unexpected request: ${path}`)
      const params = url.searchParams
      asked.push(params)
      const status = params.get('status')
      let rows = POSITIONS.filter((row) => !status || row.position_status?.toLowerCase() === status)
      if (status !== 'open') {
        const text = (params.get('q') ?? '').toLowerCase()
        rows = rows.filter((row) => !text || `${row.instrument_name} ${row.position_id}`.toLowerCase().includes(text))
        const actions = params.getAll('action')
        if (actions.length > 0) rows = rows.filter((row) => actions.includes(row.action ?? ''))
        const sort = params.get('sort') as keyof Position | null
        if (sort) {
          const way = params.get('direction') === 'asc' ? 1 : -1
          rows = [...rows].sort((a, b) => way * (Number(a[sort]) - Number(b[sort])))
        }
        const offset = Number(params.get('offset') ?? 0)
        const body = { items: rows.slice(offset, offset + Number(params.get('limit'))), total: rows.length }
        return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      return new Response(JSON.stringify({ items: rows, total: rows.length }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
}

function Address() {
  const location = useLocation()
  return <output aria-label="address">{location.pathname + location.search}</output>
}

function renderAt(address: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
        <MemoryRouter initialEntries={[address]}>
          <RouterRoot>
            <Routes>
              <Route path="positions" element={<PositionsPage />} />
            </Routes>
            <Address />
          </RouterRoot>
        </MemoryRouter>
      </AuthContext.Provider>
    </QueryClientProvider>,
  )
}

const last = () => asked[asked.length - 1]
/** The rows shown, each by the barrier of its turbo (24,000 for the latest position, ten more for each one before). */
const barriers = () => screen.getAllByText(/NASDAQ-100 KO \d+ SG$/).map((name) => Number(/KO (\d+)/.exec(name.textContent ?? '')?.[1]))
const address = () => screen.getByLabelText('address').textContent
/** What the table says it shows of how many ("Showing 1–20 of 64 records"), its figures drawn each in an element. */
const shown = () => screen.getAllByText((_, element) => /^Showing .* records$/.test(element?.textContent ?? '')).at(-1)?.textContent

afterEach(() => vi.unstubAllGlobals())

describe('the closed positions, paged by the server', () => {
  it('asks for one page, says how many there are in all, and asks for the next', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions?status=closed')

    await screen.findByText(/KO 24020 SG/)
    expect(last().toString()).toBe('status=closed&limit=20&offset=0')
    expect(barriers()).toHaveLength(20)
    expect(shown()).toBe('Showing 1–20 of 64 records')

    await user.click(screen.getByRole('button', { name: 'Next page' }))

    await screen.findByText(/KO 24220 SG/)
    expect(last().get('offset')).toBe('20')
    expect(barriers()[0]).toBe(24220)
    expect(shown()).toBe('Showing 21–40 of 64 records')
    // The page is in the address: a reload, or the browser's Back, shows the same rows.
    expect(address()).toBe('/positions?status=closed&page=2')
  })

  it('opens on the page, the sort and the size its address says', async () => {
    serve()
    renderAt('/positions?status=closed&sort=profit_loss&order=asc&page=2&size=10')

    // By what each made, the least first: the server's order, of which the second ten.
    await screen.findByText(/KO 24120 SG/)
    expect(last().toString()).toBe('status=closed&sort=position_profit_loss&direction=asc&limit=10&offset=10')
    expect(barriers()).toEqual([24120, 24130, 24140, 24150, 24160, 24170, 24180, 24190, 24200, 24210])
    expect(shown()).toBe('Showing 11–20 of 64 records')
  })

  it('has the server sort by the column chosen, over every position and not the page shown', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions?status=closed')
    await screen.findByText(/KO 24020 SG/)

    await user.click(screen.getByRole('button', { name: 'Profit / loss' }))
    await waitFor(() => expect(last().get('sort')).toBe('position_profit_loss'))
    if (last().get('direction') === 'asc') await user.click(screen.getByRole('button', { name: 'Profit / loss' }))

    // The best trade of all sixty-four is the oldest one, which no first page of the latest held.
    await waitFor(() => expect(last().get('direction')).toBe('desc'))
    await waitFor(() => expect(barriers()[0]).toBe(24650))
    expect(address()).toContain('sort=profit_loss')
  })

  it('has the server search what is typed, once the typing pauses, and starts again at the first page', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions?status=closed&page=3')
    await screen.findByText(/KO 24420 SG/)
    const before = asked.length

    await user.type(screen.getByPlaceholderText(/Search/), '2461')

    await waitFor(() => expect(last().get('q')).toBe('2461'))
    expect(last().get('offset')).toBe('0')
    await waitFor(() => expect(barriers()).toEqual([24610]))
    // One request for the four keys, and none for the page the search left.
    expect(asked.slice(before).map(String)).toEqual(['status=closed&q=2461&limit=20&offset=0'])
    expect(address()).toBe('/positions?status=closed&q=2461')
  })

  it('has the server keep one direction', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions?status=closed')
    await screen.findByText(/KO 24020 SG/)

    await user.click(screen.getByRole('button', { name: /Direction: Short/ }))

    // A short on one of four: sixteen of the sixty-four closed.
    await waitFor(() => expect(last().getAll('action')).toEqual(['short']))
    await waitFor(() => expect(shown()).toBe('Showing 1–16 of 16 records'))
    expect(barriers().every((barrier) => (barrier - 24000) % 40 === 0)).toBe(true)
    expect(address()).toBe('/positions?status=closed&action=short')
  })

  it('saves every position the search leaves, not the page shown', async () => {
    const user = userEvent.setup()
    const saved: string[] = []
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: (blob: Blob) => (saved.push(String(blob.size)), 'blob:x'), revokeObjectURL: () => {} }))
    serve()
    renderAt('/positions?status=closed&page=2')
    await screen.findByText(/KO 24220 SG/)

    await user.click(screen.getByRole('button', { name: 'Export CSV' }))

    await waitFor(() => expect(last().toString()).toBe('status=closed&offset=0&limit=2000'))
    await waitFor(() => expect(saved).toHaveLength(1))
  })
})

describe('the tabs', () => {
  it("keep the rows of the one left under their own title until the chosen one's are there", async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions')
    await screen.findByText(/KO 24000 SG/)

    // The server takes its time over the closed ones.
    const answer = fetch
    let release = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    vi.stubGlobal('fetch', vi.fn(async (path: string) => held.then(() => answer(path))))
    await user.click(screen.getByRole('link', { name: 'Closed' }))

    expect(screen.getByRole('link', { name: 'Closed' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByText('Open positions')).toBeInTheDocument()
    expect(screen.queryByText('Closed positions')).not.toBeInTheDocument()
    expect(barriers()).toEqual([24000, 24010])

    release()

    expect(await screen.findByText('Closed positions')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('Open positions')).not.toBeInTheDocument())
    expect(barriers()).toHaveLength(20)
  })
})

describe('the open positions', () => {
  it('come whole and are paged by the table: nothing is asked of the server for a search', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions')

    await screen.findByText(/KO 24000 SG/)
    expect(last().toString()).toBe('status=open&limit=2000')
    expect(barriers()).toEqual([24000, 24010])
    const before = asked.length

    await user.type(screen.getByPlaceholderText(/Search/), '24010')

    await waitFor(() => expect(barriers()).toEqual([24010]))
    expect(address()).toBe('/positions?q=24010')
    expect(asked.slice(before).every((params) => params.toString() === 'status=open&limit=2000')).toBe(true)
  })

  it('say where WATA sells one once its row is opened, over its chart', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions')
    await screen.findByText(/KO 24010 SG/)

    await user.click(screen.getAllByRole('button', { name: 'Expand row details' })[0])

    expect(await screen.findByText(/stop-loss\)/)).toHaveTextContent('€7.16')
    expect(screen.getByText('Sold at 21:55 on 23 Oct 2026 whatever its price, the end of the day')).toBeInTheDocument()
    expect(await screen.findByText(/^No recorded price of its turbo to draw/)).toBeInTheDocument()
  })

  it('say nothing of an exit of one that is closed', async () => {
    const user = userEvent.setup()
    serve()
    renderAt('/positions?status=closed')
    await screen.findByText(/KO 24020 SG/)

    await user.click(screen.getAllByRole('button', { name: 'Expand row details' })[0])

    expect(await screen.findByText(/was not recorded by the price recorder/)).toBeInTheDocument()
    expect(screen.queryByText(/^Sold at/)).not.toBeInTheDocument()
  })
})
