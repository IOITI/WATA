import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { describe, expect, it, vi } from 'vitest'

import { SESSION_KEY } from './auth-context'
import { useSessionRemoval } from './useSessionRemoval'

const ROUTINES = [{ id: 'morning' }, { id: 'evening' }]

function Routines({ onRemove }: { onRemove: (routine: { id: string }) => unknown }) {
  const removal = useSessionRemoval({ title: 'Routine removed', duration: 80, onRemove })
  return removal.kept(ROUTINES).map((routine) => (
    <button key={routine.id} type="button" onClick={() => removal.remove(routine)}>
      Remove {routine.id}
    </button>
  ))
}

describe('what is removed in a session', () => {
  it('is asked of the server once its Undo has run out, and not once the session has ended', async () => {
    const user = userEvent.setup()
    const onRemove = vi.fn()
    const queryClient = new QueryClient()
    queryClient.setQueryData(SESSION_KEY, { authenticated: true })
    render(
      <QueryClientProvider client={queryClient}>
        <ToastProvider>
          <Routines onRemove={onRemove} />
        </ToastProvider>
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Remove morning' }))
    await waitFor(() => expect(onRemove).toHaveBeenCalledExactlyOnceWith(ROUTINES[0]))

    await user.click(screen.getByRole('button', { name: 'Remove evening' }))
    expect(screen.queryByRole('button', { name: 'Remove evening' })).not.toBeInTheDocument()
    // As AuthProvider has it, the operator signing out or a request refused.
    act(() => queryClient.setQueryData(SESSION_KEY, null))
    expect(await screen.findByRole('button', { name: 'Remove evening' })).toBeInTheDocument()
    expect(onRemove).toHaveBeenCalledTimes(1)
  })
})
