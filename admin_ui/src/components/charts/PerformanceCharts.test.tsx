import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import type { DailyPerformance } from '@/lib/types'

import { CumulativeProfitChart } from './PerformanceCharts'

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
