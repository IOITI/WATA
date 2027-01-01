import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ToastProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router'

import { FollowContext } from '@/features/live/follow-context'
import { openPosition, overview } from '@/test/overview'
import { SignedIn } from '@/test/session'

import { ClosePositionButton } from './ClosePositionButton'

/** What was asked of the server, in order, and how it answers: changed by a test. */
let asked: string[] = []
let answers: Record<string, () => Promise<Response> | Response> = {}
/** The card of the shell that follows the sale to its end, in place of a toast. */
const follow = vi.fn()

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

const CLOSE = 'POST /api/actions/close-position'
const PAUSE = 'POST /api/actions/pause-entries'

beforeEach(() => {
  follow.mockClear()
  asked = []
  answers = {
    'GET /api/overview': () => json(overview()),
    [CLOSE]: () => json({ status: 'requested', position_id: '5002' }),
    [PAUSE]: () => json({ entries_paused_since: '2026-10-23T14:00:00Z' }),
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, { method = 'GET' }: RequestInit = {}) => {
      const request = `${method} ${path}`
      if (method !== 'GET') asked.push(request)
      const answer = answers[request]
      if (!answer) throw new Error(`Unexpected request: ${request}`)
      return answer()
    }),
  )
})

afterEach(() => vi.unstubAllGlobals())

async function opened() {
  const user = userEvent.setup()
  render(
    <SignedIn>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ToastProvider>
          <MemoryRouter>
            <FollowContext.Provider value={follow}>
              <ClosePositionButton position={openPosition('5002', 'TURBO LONG NASDAQ-100 KO 24150 SG')} />
            </FollowContext.Provider>
          </MemoryRouter>
        </ToastProvider>
      </QueryClientProvider>
    </SignedIn>,
  )
  await user.click(screen.getByRole('button', { name: 'Close' }))
  const dialog = await screen.findByRole('dialog', { name: 'Close this position' })
  return { user, dialog, pause: () => within(dialog).getByRole('checkbox', { name: /^Also pause new entries/ }) }
}

/** The gesture that asks for the sale, as a keyboard makes it. */
async function slide(user: ReturnType<typeof userEvent.setup>, dialog: HTMLElement) {
  within(dialog).getByRole('slider').focus()
  await user.keyboard('{Enter}')
}

describe('closing a position by hand', () => {
  it('sells, and leaves new entries as they are unless told otherwise', async () => {
    const { user, dialog, pause } = await opened()
    expect(pause()).not.toBeChecked()

    await slide(user, dialog)

    await waitFor(() => expect(follow).toHaveBeenCalledWith(expect.objectContaining({ kind: 'close', positionId: '5002', amount: 260 })))
    expect(asked).toEqual([CLOSE])
  })

  it('pauses new entries with it once asked, the sale leaving first and waiting for nothing', async () => {
    // The sale's answer takes its time: the pause does not wait for it, nor the sale for the pause.
    let sold = () => {}
    answers[CLOSE] = () => new Promise((resolve) => (sold = () => resolve(json({ status: 'requested', position_id: '5002' }))))
    const { user, dialog, pause } = await opened()
    await user.click(pause())

    await slide(user, dialog)

    await waitFor(() => expect(asked).toEqual([CLOSE, PAUSE]))
    expect(await screen.findByText('New entries paused')).toBeInTheDocument()
    expect(follow).not.toHaveBeenCalled()
    sold()
    await waitFor(() => expect(follow).toHaveBeenCalledOnce())
  })

  it('says apart that new entries are not paused, the sale asked all the same', async () => {
    answers[PAUSE] = () => json({ detail: 'The database does not answer' }, 503)
    const { user, dialog, pause } = await opened()
    await user.click(pause())

    await slide(user, dialog)

    await waitFor(() => expect(follow).toHaveBeenCalledOnce())
    expect(await screen.findByText('New entries are not paused')).toBeInTheDocument()
    expect(screen.getByText('The database does not answer')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('stays open with why the sale was refused, whatever became of the pause', async () => {
    answers[CLOSE] = () => json({ detail: 'RabbitMQ cannot be reached' }, 503)
    const { user, dialog, pause } = await opened()
    await user.click(pause())

    await slide(user, dialog)

    expect(await within(dialog).findByText('RabbitMQ cannot be reached')).toBeInTheDocument()
    expect(await screen.findByText('New entries paused')).toBeInTheDocument()
    expect(follow).not.toHaveBeenCalled()
  })

  it('offers no pause while entries are paused already, and says so', async () => {
    answers['GET /api/overview'] = () => json(overview({ entries_paused_since: '2026-10-23T12:00:00Z' }))
    const { user, dialog } = await opened()

    expect(await within(dialog).findByText('New entries are paused: no signal buys again after it.')).toBeInTheDocument()
    expect(within(dialog).queryByRole('checkbox')).not.toBeInTheDocument()

    await slide(user, dialog)
    await waitFor(() => expect(follow).toHaveBeenCalledOnce())
    expect(asked).toEqual([CLOSE])
  })

  it('forgets the box once left: the next close asks again', async () => {
    const { user, dialog, pause } = await opened()
    await user.click(pause())
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(within(await screen.findByRole('dialog')).getByRole('checkbox')).not.toBeChecked()
  })
})
