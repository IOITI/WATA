import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import type { JournalEntry } from '@/lib/types'

import { JournalPanel } from './JournalPanel'

const ENTRY = {
  signal_uuid: 'tv-1',
  action: 'long',
  indice: 'us100',
  confidence: null,
  signal_timestamp: '2026-10-13T07:30:00Z',
  received_timestamp: '2026-10-13T07:31:01Z',
  decided_at: '2026-10-13T07:31:02Z',
  outcome: 'refused',
  reason: 'Max trades per day reached',
  position_id: null,
  order_id: null,
} as unknown as JournalEntry

function serve(total: number) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      if (!path.startsWith('/api/journal')) throw new Error(`Unexpected request: ${path}`)
      return new Response(JSON.stringify({ items: [ENTRY], total }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
}

function renderPanel() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <JournalPanel timeZone="Europe/Paris" />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('the signal journal', () => {
  it('says how many signals the trader dealt with where it shows the latest of them only', async () => {
    serve(1234)
    renderPanel()

    expect(await screen.findByText('Max trades per day reached')).toBeInTheDocument()
    expect(screen.getByText(/1 of 1,234 are loaded\. The latest ones: what is searched and sorted here\./)).toBeInTheDocument()
  })

  it('says nothing of it where it holds them all', async () => {
    serve(1)
    renderPanel()

    expect(await screen.findByText('Max trades per day reached')).toBeInTheDocument()
    expect(screen.queryByText(/are loaded/)).not.toBeInTheDocument()
  })
})
