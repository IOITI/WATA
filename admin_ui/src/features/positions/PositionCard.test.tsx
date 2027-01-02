import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { Position, Session } from '@/lib/types'
import { exits } from '@/test/exits'
import { openPosition } from '@/test/overview'

import { PositionCard } from './PositionCard'

const NOW = Date.parse('2026-10-23T14:00:00Z')
const SESSION = { authenticated: true, version: '1.0.6', timezone: 'Europe/Paris', actions_enabled: true } as Session

beforeEach(() => {
  // No turbo is recorded: the chart is the position monitor's values.
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ turbo: null, index: null, day: null, signal: null }), { status: 200, headers: { 'Content-Type': 'application/json' } })))
})

afterEach(() => vi.unstubAllGlobals())

function renderCard(changes: Partial<Position> = {}, session: Partial<Session> = {}) {
  render(
    <AuthContext.Provider value={{ session: { ...SESSION, ...session }, error: null, login: async () => {}, logout: async () => {} }}>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ToastProvider>
          <MemoryRouter>
            <PositionCard
              position={openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG', { exits: exits(), ...changes })}
              timeZone="Europe/Paris"
              now={NOW}
              actionsEnabled={session.actions_enabled ?? true}
            />
          </MemoryRouter>
        </ToastProvider>
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
}

describe('the card of an open position', () => {
  it('says what was bought, since when, the best it made, and every way it is sold', async () => {
    const user = userEvent.setup()
    renderCard()

    expect(screen.getByText(/held since 14:30/)).toHaveTextContent('260 at €8.42, held since 14:30 (1 h 30). Best so far +1.80%')
    expect(screen.getByText('Sold at 21:55 whatever its price, the end of the day')).toBeInTheDocument()

    await user.click(screen.getByText('Every exit'))
    expect(screen.getByText('Trailing stop').closest('div')).toHaveTextContent('Trailing stopOff')
    expect(screen.getByText('Take-profit').closest('div')).toHaveTextContent('+60.00% · €13.47')
  })

  it('says what the position monitor has not yet: no figure is made up', () => {
    renderCard({ live_performance_percent: null, live_bid: null, live_observed_at: null })

    expect(screen.getByText('waiting for the monitor')).toBeInTheDocument()
  })

  it('says that other exits were saved, which the position monitor takes once restarted', () => {
    renderCard({ exits: exits({ saved_since: true }) })

    expect(screen.getByText(/, stop-loss/).closest('p')).toHaveTextContent('Sold at −15.00% (€7.16, stop-loss) or +1.50% (€8.55, the day’s target)')
    expect(screen.getByText(/^Other exits were saved/)).toHaveTextContent(
      'Other exits were saved since the position monitor started. It sells by these until it is restarted, on System.',
    )
    expect(screen.getByRole('link', { name: 'System' })).toHaveAttribute('href', '/system')
  })

  it('gives the exits saved as such, never as where it is sold, when what the position monitor runs with is not known', () => {
    renderCard({ exits: exits({ saved_since: null }) })

    expect(screen.getByText(/, stop-loss/).closest('p')).toHaveTextContent('Exits saved: −15.00% (€7.16, stop-loss) or +1.50% (€8.55, the day’s target)')
    expect(screen.getByText(/^Whether the position monitor already sells by them is not known/)).toBeInTheDocument()
  })

  it('says nothing of it while the position monitor runs with what is saved', () => {
    renderCard()

    expect(screen.queryByText(/position monitor/)).not.toBeInTheDocument()
  })

  it('shows no way to close it where actions are off', () => {
    renderCard({}, { actions_enabled: false })

    expect(screen.queryByRole('button', { name: 'Close' })).not.toBeInTheDocument()
  })
})
