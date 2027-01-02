import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import type { DailyPerformance } from '@/lib/types'

import { CumulativeProfitChart, DailyProfitChart } from './PerformanceCharts'

/** Days one after the other from 1 June, a euro won each. */
function days(count: number): DailyPerformance[] {
  return Array.from({ length: count }, (_, index) => ({
    day_date: new Date(Date.UTC(2026, 5, 1 + index)).toISOString().slice(0, 10),
    trade_count: 1,
    win_count: 1,
    loss_count: 0,
    profit_loss: 1,
    cumulative_profit_loss: index + 1,
    performance_percent: 1,
  }))
}

describe('the cumulative profit and loss', () => {
  it('has all its days in a strip under it to choose a stretch of, once they are many', () => {
    const { rerender } = render(<CumulativeProfitChart days={days(20)} />)
    const from = () => screen.queryByRole('slider', { name: 'Stretch shown, from' })
    expect(screen.getByRole('img', { name: 'Cumulative profit and loss, day by day' })).toBeInTheDocument()
    expect(from()).not.toBeInTheDocument()

    rerender(<CumulativeProfitChart days={days(120)} />)
    // Whole until one is chosen.
    expect(from()).toHaveAttribute('aria-valuetext', '01 Jun 2026')
    expect(screen.getByRole('slider', { name: 'Stretch shown, to' })).toHaveAttribute('aria-valuetext', '28 Sept 2026')
  })
})

describe('the profit and loss of each day', () => {
  const day = { day_date: '2026-06-01', profit_loss: 12, cumulative_profit_loss: 12, performance_percent: 1.2 }

  it('says how many trades a day had, and how many won and lost, as far as it is known', () => {
    const { rerender } = render(<DailyProfitChart days={[{ ...day, trade_count: 3, win_count: 2, loss_count: 1 }]} />)
    const said = () => screen.getByRole('table', { name: 'Profit and loss of each day' })
    expect(said()).toHaveTextContent('3 (2 won, 1 lost)')

    // A backtest's days: their number alone.
    rerender(<DailyProfitChart days={[{ ...day, trade_count: 3 }]} />)
    expect(said()).toHaveTextContent(/Trades:? 3/)
    expect(said()).not.toHaveTextContent('won')

    // And no number is made up where there is none yet.
    rerender(<DailyProfitChart days={[day]} />)
    expect(said()).not.toHaveTextContent('Trades')
  })
})
