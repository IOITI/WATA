import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Position, PositionChartRefs, PriceBarRow, PriceBars } from '@/lib/types'
import { resetCharts, theChart } from '@/test/fakeCharts'

import { PositionChart } from './PositionChart'

vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)

const POSITION = {
  position_id: '5098',
  action: 'long',
  position_status: 'Closed',
  position_open_price: 9.31,
  position_close_price: 9.52,
  position_total_performance_percent: 2.26,
  position_max_performance_percent: 3.4,
  position_close_reason: 'Performance (Trailing Stop)',
  execution_time_open: '2026-10-13T07:31:02Z',
  execution_time_close: '2026-10-13T08:02:11Z',
  instrument_symbol: 'SG-NDX-L1',
} as unknown as Position

const REFS: PositionChartRefs = {
  turbo: 'saxo/5098',
  index: null,
  day: '2026-10-13',
  signal: { action: 'long', signal_timestamp: '2026-10-13T07:30:52Z' },
}

/** The turbo's bid from before the signal to after the sale, a bar a minute. */
function bars(): PriceBars {
  const start = Date.parse('2026-10-13T07:20:00Z') / 1000
  return {
    instrument: { ref: 'saxo/5098', provider: 'saxo', symbol: 'SG-NDX-L1' } as unknown as PriceBars['instrument'],
    from: '2026-10-13',
    to: '2026-10-13',
    timezone: 'Europe/Paris',
    interval: 60,
    columns: [],
    bars: Array.from({ length: 60 }, (_, at): PriceBarRow => [start + at * 60, 9.31, 9.33, 9.3, 9.32, 9.33, 9.35, 9.32, 9.34, 7]),
  }
}

let refs: PositionChartRefs

beforeEach(() => {
  resetCharts()
  refs = REFS
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      const [route] = path.split('?')
      const body = route === '/api/positions/5098/chart' ? refs : route.endsWith('/bars') ? bars() : null
      if (body === null) throw new Error(`Unexpected request: ${path}`)
      return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
})

afterEach(() => vi.unstubAllGlobals())

function renderChart() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <PositionChart position={POSITION} />
    </QueryClientProvider>,
  )
}

describe("a closed position's chart", () => {
  it('can be played again, from a little before its signal to a little after its sale', async () => {
    renderChart()

    const playback = await screen.findByRole('group', { name: 'The trade, played again' })
    expect(theChart().series.length).toBeGreaterThan(0)
    expect(within(playback).getByRole('button', { name: 'Play' })).toBeInTheDocument()
    const moment = within(playback).getByRole('slider')
    expect(moment).toHaveAttribute('min', String(Date.parse('2026-10-13T07:25:52Z')))
    expect(moment).toHaveAttribute('max', String(Date.parse('2026-10-13T08:07:11Z')))
  })

  it('has nothing to play where its turbo was not recorded', async () => {
    refs = { ...REFS, turbo: null }
    renderChart()

    expect(await screen.findByText(/was not recorded by the price recorder/)).toBeInTheDocument()
    expect(screen.queryByRole('group')).not.toBeInTheDocument()
  })
})
