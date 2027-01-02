import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Watchlist } from '@/lib/types'
import { stubPhone } from '@/test/phone'
import { WithTrail } from '@/test/WithTrail'

import { WatchlistPage } from './WatchlistPage'

const SEEN = '2026-10-23T09:00:00+00:00'
const WATCHLIST: Watchlist = {
  enabled: true,
  items: [
    { indice: 'us100', direction: 'long', available: true, stale: false, description: 'TURBO LONG NASDAQ-100 KO 24150 SG', symbol: 'X1TST',
      currency: 'EUR', latest_bid: 9.5, latest_ask: 9.51, price_updated_at: SEEN, search_refreshed_at: SEEN },
    { indice: 'us100', direction: 'short', available: false, search_refreshed_at: SEEN },
  ],
}

let watchlist: Watchlist

beforeEach(() => {
  watchlist = WATCHLIST
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(watchlist), { headers: { 'Content-Type': 'application/json' } })))
})
afterEach(() => vi.unstubAllGlobals())

function renderPage() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <WithTrail>
          <WatchlistPage />
        </WithTrail>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('the watchlist', () => {
  it('names each line by its index and its direction together, which stay in sight as the others scroll', async () => {
    renderPage()
    const [long, short] = within(await screen.findByRole('table')).getAllByRole('row').slice(1)
    expect(within(long).getAllByRole('cell')[0]).toHaveTextContent('us100Long')
    expect(long).toHaveTextContent('TURBO LONG NASDAQ-100 KO 24150 SG')
    expect(long).toHaveTextContent('Ready')
    expect(within(short).getAllByRole('cell')[0]).toHaveTextContent('us100Short')
    expect(short).toHaveTextContent('Nothing cached')
  })

  it('says on a phone whether each is ready, with nothing to scroll to', async () => {
    stubPhone()
    renderPage()
    const [long, short] = within(await screen.findByRole('list', { name: 'Turbos kept ready' })).getAllByRole('listitem')
    expect(long).toHaveTextContent(/^us100LongReadyTURBO LONG NASDAQ-100 KO 24150 SGBid €9\.50 · ask €9\.51 · seen /)
    expect(short).toHaveTextContent(/^us100ShortNothing cachedSearched /)
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })

  it('says why there is none', async () => {
    watchlist = { enabled: true, items: [] }
    renderPage()
    expect(await screen.findByText(/No index is allowed in the configuration/)).toBeInTheDocument()
  })
})
