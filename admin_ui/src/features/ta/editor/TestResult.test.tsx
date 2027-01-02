import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { readChartColours, ThemeProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { charts, resetCharts, seriesOf, theChart } from '@/test/fakeCharts'
import { stubSystemTheme } from '@/test/systemTheme'

import type { Candle } from '../engine/workerProtocol'

import type { TestDone } from './TestPanel'
import { TestResult } from './TestResult'

vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)

// 20 minute bars: 10 on the evening of the 20th (the warm-up), 10 on the 21st, Paris time.
const START = Date.parse('2026-10-20T21:50:00Z')
const at = (index: number) => START + index * 60_000
const CANDLES: Candle[] = Array.from({ length: 20 }, (_, index) => {
  const close = 24_000 + index * 2.5
  return { openTime: at(index), closeTime: at(index + 1), open: close - 1, high: close + 3, low: close - 3, close, volume: 1 }
})

const DONE: TestDone = {
  day: '2026-10-21',
  ticker: { provider: 'capital', key: 'US100', side: 'bid', rangeTicks: null },
  timeframe: '1',
  candles: CANDLES,
  response: {
    milliseconds: 41,
    bars: 20,
    plots: [
      { title: 'Fast EMA', points: 20, last: 24_045.6, data: CANDLES.slice(10).map((candle) => [candle.openTime, candle.close - 0.4] as [number, number]) },
      { title: 'RSI', points: 20, last: 55, data: CANDLES.slice(10).map((candle) => [candle.openTime, 55] as [number, number]) },
    ],
    alerts: [
      { type: 'alertcondition', title: 'Long', message: '{"action": "long"}', barIndex: 12, time: at(12) },
      { type: 'alertcondition', title: 'Long', message: '', barIndex: 3, time: at(3) },
    ],
    warnings: [],
  },
}

beforeEach(resetCharts)
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('the result of a test', () => {
  it('draws the day with the plots near the prices and the alerts on their bars, and names what is not drawn', () => {
    render(<TestResult run={DONE} scriptName="EMA" timeZone="Europe/Paris" />)

    const chart = theChart()
    expect(seriesOf(chart, 'Candlestick')?.data).toHaveLength(10)
    expect(seriesOf(chart, 'Candlestick')?.markers.map((marker) => marker.text)).toEqual(['Long'])
    // The plot near the prices, in the first of the colours runs compared on one chart take.
    const line = seriesOf(chart, 'Line')
    expect(line?.data).toHaveLength(10)
    expect(line?.options.color).toBe(readChartColours().compare[0])
    // Named with its value among the figures of the bar read; the plot left out is named too.
    const figures = screen.getByText('Last bar').closest('dl') as HTMLElement
    expect(within(figures).getByText('Fast EMA').closest('div')).toHaveTextContent('Fast EMA24,047.1')
    expect(within(figures).queryByText('RSI')).not.toBeInTheDocument()
    expect(screen.getByText('Not drawn over the prices: RSI.')).toBeInTheDocument()
    // The alert of the warm-up day is not one of the day's.
    expect(screen.getByText('Alerts on 21 Oct 2026 (1)')).toBeInTheDocument()
    expect(screen.getByText('TradingView Lightweight Charts™', { exact: false })).toBeInTheDocument()
  })

  it('brings an alert chosen in the list into view on the chart', async () => {
    const user = userEvent.setup()
    render(<TestResult run={DONE} scriptName="EMA" timeZone="Europe/Paris" />)

    await user.click(screen.getByRole('button', { name: /Long/ }))

    const candles = seriesOf(theChart(), 'Candlestick')?.data as { time: number }[]
    expect(theChart().range).toEqual({ from: candles[0].time, to: candles[9].time })
  })

  it('reads an alert with its bar, by its line or by the chart, and plays the day again', async () => {
    render(<TestResult run={DONE} scriptName="EMA" timeZone="Europe/Paris" />)
    const chart = theChart()
    // The alert is on the third bar of the day.
    const time = seriesOf(chart, 'Candlestick')!.data[2].time
    const alert = screen.getByRole('button', { name: /Long/ }).closest('li')!

    act(() => chart.hover(time))
    expect(alert).toHaveAttribute('data-lit')
    act(() => chart.hover())
    await waitFor(() => expect(alert).not.toHaveAttribute('data-lit'))

    fireEvent.pointerOver(alert, { pointerType: 'mouse' })
    expect(chart.crosshair?.time).toBe(time)
    expect(screen.getByRole('group', { name: 'The day, played again' })).toBeInTheDocument()
  })

  it('shows another result whole, wherever the one before it was paused', () => {
    const result = (run: TestDone) => <TestResult run={run} scriptName="EMA" timeZone="Europe/Paris" />
    const { rerender } = render(result(DONE))
    const handle = screen.getByRole('slider', { name: 'Moment' })
    const whole = handle.getAttribute('aria-valuetext')
    fireEvent.keyDown(handle, { key: 'Home' })
    const paused = handle.getAttribute('aria-valuetext')
    expect(paused).not.toBe(whole)
    // Drawn again, it stays where it is; the same day run again is another result.
    rerender(result(DONE))
    expect(handle).toHaveAttribute('aria-valuetext', paused)
    rerender(result({ ...DONE }))
    expect(handle).toHaveAttribute('aria-valuetext', whole)
  })

  it('keeps its chart in another theme, which takes that theme\'s colours where it stands', async () => {
    // The theme followed is the system's, which goes light.
    const system = stubSystemTheme(true)
    render(
      <ThemeProvider>
        <TestResult run={DONE} scriptName="EMA" timeZone="Europe/Paris" />
      </ThemeProvider>,
    )
    const first = theChart()
    const dark = first.options.layout.textColor

    act(() => system.set(false))

    await waitFor(() => expect(first.options.layout.textColor).toBe(readChartColours().text))
    expect(first.options.layout.textColor).not.toBe(dark)
    expect(first.removed).toBe(false)
    expect(charts).toHaveLength(1)
    expect(seriesOf(first, 'Line')?.options.color).toBe(readChartColours().compare[0])
    expect(seriesOf(first, 'Candlestick')?.data).toHaveLength(10)
  })
})
