import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'

import { SettingsSteps } from './SettingsSteps'

function Dialog() {
  const [reviewing, setReviewing] = useState(false)
  return (
    <SettingsSteps
      reviewing={reviewing}
      settings={<button type="button" onClick={() => setReviewing(true)}>Review</button>}
      review={<button type="button" onClick={() => setReviewing(false)}>Back</button>}
    />
  )
}

/** The step that holds *name* has the focus, and is not the one on its way out. */
function expectFocusOnStepOf(name: string) {
  expect(document.activeElement).toContainElement(screen.getByRole('button', { name }))
  expect(document.activeElement?.closest('[inert]')).toBeNull()
}

describe('the steps of a settings dialog', () => {
  // A step that leaves stays for 150 ms: gone back to at once, half-way, and once it has gone.
  it.each([0, 60, 400])('give the focus to the one shown, back %i ms after leaving it', async (ms) => {
    render(<Dialog />)
    for (let round = 0; round < 2; round++) {
      fireEvent.click(screen.getByRole('button', { name: 'Review' }))
      expectFocusOnStepOf('Back')
      await act(() => new Promise((resolve) => setTimeout(resolve, ms)))
      fireEvent.click(screen.getByRole('button', { name: 'Back' }))
      expectFocusOnStepOf('Review')
      await act(() => new Promise((resolve) => setTimeout(resolve, ms)))
    }
  })
})
