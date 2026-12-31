import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'

import type { DocFound } from '@/lib/types'
import { DOCS, EXITS_PAGE } from '@/test/docs'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { DocPage } from './DocPage'
import { DocsButton } from './DocsButton'
import { DocsPage } from './DocsPage'

const FOUND: DocFound[] = [
  { section: 'trading', page: 'exits', title: 'Exits', summary: EXITS_PAGE.summary, heading: 'Stop-loss', anchor: 'stop-loss', excerpt: 'The turbo is sold once it has lost what you set.' },
  { section: 'trading', page: 'market-hours', title: 'Market hours', summary: 'When WATA trades.', heading: null, anchor: null, excerpt: 'Nothing is bought when a stop would not be watched.' },
]

const asked: string[] = []

function Address() {
  const { pathname, search, hash } = useLocation()
  return <output aria-label="address">{pathname + search + hash}</output>
}

function renderAt(at: string, { agent = false, more = {} as Record<string, unknown> } = {}) {
  asked.length = 0
  const bodies: Record<string, unknown> = {
    '/api/docs': DOCS,
    '/api/docs/pages/trading/exits': EXITS_PAGE,
    '/api/agent': { enabled: agent, model: 'claude-sonnet-5-5' },
    '/api/config/catalog': { groups: [{ id: 'exits', title: 'Exits' }] },
    ...more,
  }
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    asked.push(path)
    const search = /^\/api\/docs\/search\?q=(.*)$/.exec(path)
    const words = search && decodeURIComponent(search[1].replaceAll('+', ' '))
    const body = search ? { query: words, found: words === 'zebra' ? [] : FOUND } : bodies[path]
    return new Response(JSON.stringify(body ?? { detail: 'The documentation has no page' }), {
      status: body ? 200 : 404, headers: { 'Content-Type': 'application/json' },
    })
  }))
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[at]}>
        <SignedIn>
          <WithTrail>
            <DocsButton />
            <Routes>
              <Route path="docs" element={<DocsPage />} />
              <Route path="docs/:section/:page" element={<DocPage />} />
              <Route path="*" element={<p>A page of the console</p>} />
            </Routes>
            <Address />
          </WithTrail>
        </SignedIn>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const address = () => screen.getByRole('status', { name: 'address' })

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('the documentation', () => {
  it('shows its sections, each page a link with what it is about', async () => {
    renderAt('/docs')

    expect(await screen.findByRole('heading', { name: 'Trading' })).toBeInTheDocument()
    expect(screen.getByText(DOCS.summary)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Exits' })).toHaveAttribute('href', '/docs/trading/exits')
    expect(screen.getByText('Why and when WATA sells a position.')).toBeInTheDocument()
    expect(screen.getAllByRole('listitem').map((item) => within(item).queryByRole('link')?.textContent).filter(Boolean))
      .toEqual(expect.arrayContaining(['Install and start', 'Exits', 'Market hours']))
    // The trail's address of a section (/docs#trading) is there.
    expect(document.getElementById('trading')).toContainElement(screen.getByRole('link', { name: 'Exits' }))
  })

  it('finds the parts of its pages, asked once the typing pauses and kept in the address', async () => {
    const user = userEvent.setup()
    renderAt('/docs')
    await screen.findByRole('heading', { name: 'Trading' })

    await user.type(screen.getByRole('searchbox', { name: 'Search the documentation' }), 'stop loss')
    expect(await screen.findByRole('heading', { name: 'Found for “stop loss”' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Stop-loss' })).toHaveAttribute('href', '/docs/trading/exits#stop-loss')
    // What a page begins with is named after the page.
    expect(screen.getByRole('link', { name: 'Market hours' })).toHaveAttribute('href', '/docs/trading/market-hours')
    expect(screen.getByText('The turbo is sold once it has lost what you set.')).toBeInTheDocument()
    expect(asked.filter((path) => path.includes('search'))).toEqual(['/api/docs/search?q=stop+loss'])
    expect(address()).toHaveTextContent('/docs?q=stop+loss')

    await user.clear(screen.getByRole('searchbox', { name: 'Search the documentation' }))
    expect(await screen.findByRole('heading', { name: 'Trading' })).toBeInTheDocument()
    expect(address()).toHaveTextContent(/\/docs$/)
  })

  it('opens on the search of its address, and says when nothing has the words', async () => {
    renderAt('/docs?q=zebra', { agent: true })

    expect(await screen.findByText(/No page has these words/)).toBeInTheDocument()
    expect(screen.getByRole('searchbox', { name: 'Search the documentation' })).toHaveValue('zebra')
    expect(await screen.findByRole('link', { name: 'the AI agent' })).toHaveAttribute('href', '/agent')
  })
})

describe('a page of the documentation', () => {
  it('shows its text, its parts, and where it is', async () => {
    renderAt('/docs/trading/exits')

    expect(await screen.findByRole('heading', { level: 1, name: 'Exits' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 2, name: 'Stop-loss' })).toHaveAttribute('id', 'stop-loss')
    expect(screen.getByRole('heading', { level: 3, name: 'How far it follows' })).toBeInTheDocument()
    // Its links are the server's: a page of the documentation, at the part named.
    expect(screen.getAllByRole('link', { name: 'Install and start' }).map((link) => link.getAttribute('href'))).toContain('/docs/start/install#passwords')
    const trail = screen.getAllByRole('navigation', { name: 'Breadcrumb' })[0]
    await waitFor(() => expect(within(trail).getByRole('link', { name: 'Trading' })).toHaveAttribute('href', '/docs#trading'))
    expect(within(trail).getByRole('link', { name: 'Documentation' })).toHaveAttribute('href', '/docs')
  })

  it('lists its parts beside it, and its first level over it where there is no room', async () => {
    renderAt('/docs/trading/exits')
    await screen.findByRole('heading', { level: 1, name: 'Exits' })

    const lists = screen.getAllByRole('navigation', { name: 'On this page' })
    expect(lists).toHaveLength(2)
    const words = lists.map((list) => within(list).queryAllByRole('link').map((link) => link.getAttribute('href')))
    expect(words).toContainEqual(['#stop-loss', '#trailing-stop', '#how-far-it-follows'])
  })

  it('shows a picture in the size it will have, and its dark twin', async () => {
    renderAt('/docs/trading/exits')

    const pictures = await screen.findAllByAltText('A position that follows the index up')
    expect(pictures[0]).toHaveAttribute('src', '/api/docs/pictures/stop.svg?v=0123456789ab')
    expect(pictures[0]).toHaveAttribute('width', '760')
    expect(document.querySelector('[src="/api/docs/pictures/stop-dark.svg?v=ba9876543210"]')).toBeInTheDocument()
  })

  it('leads to the pages of the console it is about, and to the pages around it', async () => {
    const user = userEvent.setup()
    renderAt('/docs/trading/exits')

    expect(await screen.findByRole('link', { name: 'Open Exits' })).toHaveAttribute('href', '/exits')
    await user.click(screen.getByRole('button', { name: 'Other pages it is about' }))
    expect(await screen.findByRole('menuitem', { name: 'Configuration › Exits' })).toHaveAttribute('href', '/config/exits')

    const around = screen.getByRole('navigation', { name: 'Pages before and after' })
    expect(within(around).getByRole('link', { name: /Install and start/ })).toHaveAttribute('href', '/docs/start/install')
    expect(within(around).getByRole('link', { name: /Market hours/ })).toHaveAttribute('href', '/docs/trading/market-hours')
  })

  it('is asked of the AI agent only while it is on', async () => {
    renderAt('/docs/trading/exits')
    await screen.findByRole('heading', { level: 1, name: 'Exits' })
    expect(screen.queryByRole('link', { name: 'Ask the AI agent' })).not.toBeInTheDocument()
  })

  it('is the subject of what the AI agent is asked', async () => {
    renderAt('/docs/trading/exits', { agent: true })
    expect((await screen.findByRole('link', { name: 'Ask the AI agent' })).getAttribute('href')).toMatch(/about=doc(:|%3A)trading(\/|%2F)exits/)
  })

  it('says so when there is no such page', async () => {
    renderAt('/docs/trading/nothing')

    expect(await screen.findByRole('heading', { name: 'No such page' })).toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: /Documentation/ }).some((link) => link.getAttribute('href') === '/docs')).toBe(true)
  })
})

describe('the documentation of the page shown', () => {
  it('is a press away, under the page it explains or one below it', async () => {
    renderAt('/config/exits')
    expect(await screen.findByRole('link', { name: 'Documentation: Exits' })).toHaveAttribute('href', '/docs/trading/exits')
  })

  it('is its contents where no page is about this one, and nothing on the documentation itself', async () => {
    renderAt('/positions')
    await waitFor(() => expect(asked).toContain('/api/docs'))
    expect(screen.getByRole('link', { name: 'Documentation' })).toHaveAttribute('href', '/docs')
  })

  it('is not offered on the documentation itself', async () => {
    renderAt('/docs')
    await screen.findByRole('heading', { name: 'Trading' })
    expect(screen.queryByRole('link', { name: /^Documentation:/ })).not.toBeInTheDocument()
  })
})
