import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'

import type { BacktestRunListed } from '@/lib/types'
import { listedRun } from '@/test/backtests'

import { AskedRun } from './AskedRun'

function shown(state: BacktestRunListed['status']['state'], doneText = 'The stress is done') {
  return (
    <MemoryRouter>
      <AskedRun run={listedRun({ name: 'Stress: Smoke EMA cross', status: { state, error: state === 'failed' ? 'Out of memory' : null } })} doneText={doneText}>
        <p>What the fills leave of it</p>
      </AskedRun>
    </MemoryRouter>
  )
}

describe('a run asked for from another one’s page', () => {
  it('opens what it found under its line as it ends, and says so', async () => {
    const { rerender } = render(shown('running'))
    const link = screen.getByRole('link', { name: 'Stress: Smoke EMA cross' })
    expect(screen.queryByText('What the fills leave of it')).not.toBeInTheDocument()

    rerender(shown('done'))

    expect(screen.getByText('What the fills leave of it')).toBeInTheDocument()
    // The same line, not another in its place.
    expect(screen.getByRole('link', { name: 'Stress: Smoke EMA cross' })).toBe(link)
    await waitFor(() => expect(screen.getByText('The stress is done')).toBeInTheDocument())
  })

  it('says nothing of one that was over already, and shows nothing of one that failed', async () => {
    // Words of its own: what another test had said is still in the page's live region.
    const words = 'The random fills are done'
    const { rerender } = render(shown('done', words))
    expect(screen.getByText('What the fills leave of it')).toBeInTheDocument()
    expect(screen.queryByText(words)).not.toBeInTheDocument()

    rerender(shown('running', words))
    rerender(shown('failed', words))
    await waitFor(() => expect(screen.queryByText('What the fills leave of it')).not.toBeInTheDocument())
    expect(screen.queryByText(words)).not.toBeInTheDocument()
  })
})
