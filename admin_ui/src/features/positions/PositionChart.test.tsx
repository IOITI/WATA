import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Position, PositionChartRefs, PriceBarRow, PriceBars } from '@/lib/types'
import { exits } from '@/test/exits'
import { allSeriesOf, resetCharts, theChart } from '@/test/fakeCharts'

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
/** What was asked of the bars, and what they are: changed by a test. */
let asked: string[] = []
let served: () => PriceBars | null = bars

beforeEach(() => {
  resetCharts()
  refs = REFS
  asked = []
  served = bars
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      const [route, question] = path.split('?')
      if (route.endsWith('/bars')) asked.push(question)
      const body = route === '/api/positions/5098/chart' ? refs : route.endsWith('/bars') ? served() : null
      if (body === null) throw new Error(`Unexpected request: ${path}`)
      return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
})

afterEach(() => vi.unstubAllGlobals())

function renderChart(position = POSITION, today?: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <PositionChart position={position} today={today} />
    </QueryClientProvider>,
  )
  return queryClient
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

describe("an open position's chart", () => {
  const OPEN = {
    ...POSITION, position_status: 'Open', position_close_price: null, position_total_performance_percent: null, position_close_reason: null,
    execution_time_close: null, instrument_name: 'TURBO LONG NASDAQ-100 KO 24150 SG', exits: exits(),
  } as Position
  const lines = () => allSeriesOf(theChart(), 'Line').length

  it('is its recorded turbo from half an hour before the purchase, with where WATA sells it, and nothing to play again', async () => {
    renderChart(OPEN, '2026-10-14')

    expect(await screen.findByText('Its bid every ten seconds and the index below, with the price paid and where WATA sells it.')).toBeInTheDocument()
    const question = new URLSearchParams(asked[0])
    // Held since the day before: to today, and no more of that day than is looked at.
    expect([question.get('from'), question.get('to')]).toEqual(['2026-10-13', '2026-10-14'])
    expect(question.get('after')).toBe(String(Date.parse('2026-10-13T07:01:02Z') / 1000))
    expect(lines()).toBe(3)
    expect(screen.queryByRole('group', { name: 'The trade, played again' })).not.toBeInTheDocument()
  })

  it('takes the bars that came since without leaving the chart', async () => {
    const queryClient = renderChart(OPEN, '2026-10-13')
    await screen.findByText(/^Its bid every ten seconds and the index below/)
    const chart = theChart()

    served = () => {
      const answer = bars()
      const last = answer.bars.at(-1)!
      return { ...answer, bars: [...answer.bars, [last[0] + 60, 9.5, 9.6, 9.4, 9.55, 9.52, 9.62, 9.42, 9.57, 4] as PriceBarRow] }
    }
    await act(() => queryClient.refetchQueries({ queryKey: ['position-chart-bars'] }))

    await waitFor(() => expect(chart.times()).toHaveLength(61))
    expect(theChart()).toBe(chart)
  })

  it('says a level too far away to be drawn', async () => {
    renderChart({ ...OPEN, exits: exits({ rises_to: { why: 'take_profit', percent: 60, price: 14.9 } }) }, '2026-10-13')

    expect(await screen.findByText(/Take-profit \+60\.00% is too far away to be drawn\.$/)).toBeInTheDocument()
    expect(lines()).toBe(2)
  })

  const LIVE = 'Performance of TURBO LONG NASDAQ-100 KO 24150 SG over the last 15 minutes'

  it('is what the position monitor says where its turbo is not recorded', async () => {
    refs = { ...REFS, turbo: null }
    renderChart(OPEN, '2026-10-13')
    expect(await screen.findByRole('img', { name: LIVE })).toBeInTheDocument()
    expect(screen.getByText(/^No recorded price of its turbo to draw/)).toBeInTheDocument()
  })

  it('is the same while no bar of it was kept since the purchase', async () => {
    served = () => ({ ...bars(), bars: bars().bars.slice(0, 5) })
    renderChart(OPEN, '2026-10-13')
    expect(await screen.findByRole('img', { name: LIVE })).toBeInTheDocument()
  })

  it('is the same where its bars cannot be read', async () => {
    served = () => null
    renderChart(OPEN, '2026-10-13')
    expect(await screen.findByRole('img', { name: LIVE })).toBeInTheDocument()
  })
})
