import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { DayNote } from '@/lib/types'
import { CONFIGURATION, dayCauses, dayNote, LIVE_RULE } from '@/test/failures'
import { SignedIn } from '@/test/session'
import { WithTrail } from '@/test/WithTrail'

import { DayNotes } from './DayNotes'

let notes: DayNote[]
let refusal: string | null
let written: unknown[]

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

beforeEach(() => {
  notes = [dayNote()]
  refusal = null
  written = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, options: { method?: string; body?: string } = {}) => {
      const [route] = path.split('?')
      if (route === '/api/market-days/causes') return json(dayCauses())
      if (route === '/api/market-days/notes' && options.method === 'POST') {
        const body = JSON.parse(options.body ?? '{}')
        written.push(body)
        if (refusal) return json({ detail: refusal }, 400)
        const note = dayNote({ ...body, id: 'n00000009', by: 'operator' })
        notes = [...notes, note]
        return json(note, 201)
      }
      if (route === '/api/market-days/notes') return json({ total: notes.length, offset: 0, notes, next_offset: null, by_cause: {} })
      throw new Error(`Unexpected request: ${path}`)
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function show(lockbox = false) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <WithTrail>
          <SignedIn>
            <DayNotes day="2026-11-09" asset="capital/US100" lockbox={lockbox} />
          </SignedIn>
        </WithTrail>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

async function choose(...causes: string[]) {
  await userEvent.click(screen.getByRole('combobox', { name: /Causes/ }))
  for (const cause of causes) await userEvent.click(await screen.findByRole('option', { name: new RegExp(`^${cause}`) }))
  await userEvent.keyboard('{Escape}')
}

describe('The notes of a session', () => {
  it('says who wrote each, what it is about, and leads to the cause', async () => {
    show()
    const note = within(await screen.findByRole('article'))
    expect(note.getByRole('link', { name: 'Stop too tight' })).toHaveAttribute('href', '/recurring-failures/stop_tight?strategy=rule%3A0123456789ab')
    expect(await note.findByRole('link', { name: 'Cross live' })).toHaveAttribute('href', `/ta/signals/${LIVE_RULE.id}`)
  })

  it('writes the operator’s, about the live rule unless another is chosen', async () => {
    show()
    await userEvent.click(screen.getByRole('button', { name: 'Write a note' }))
    const form = within(await screen.findByRole('form', { name: 'A note of yours' }))
    expect(form.getByRole('button', { name: 'Write it' })).toBeDisabled()
    await waitFor(() => expect(form.getByRole('combobox', { name: 'Whose day' })).toHaveTextContent('Cross live'))
    await choose('Whipsaw', 'Wide spread')
    await userEvent.type(form.getByLabelText('What shows it'), 'Four trades in a quiet range.')
    await userEvent.click(form.getByRole('button', { name: 'Write it' }))
    await waitFor(() => expect(written).toEqual([
      { day: '2026-11-09', asset: 'capital/US100', causes: ['whipsaw', 'spread'], text: 'Four trades in a quiet range.', about: LIVE_RULE.strategy },
    ]))
    expect(await screen.findByText('Four trades in a quiet range.')).toBeInTheDocument()
    expect(CONFIGURATION.kind).toBe('configuration')
  })

  it('answers another note, about the same strategy, and says which stands', async () => {
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'Answer it' }))
    const form = within(await screen.findByRole('form', { name: 'Answer the note' }))
    expect(form.queryByRole('combobox', { name: 'Whose day' })).not.toBeInTheDocument()
    await userEvent.type(form.getByLabelText('What shows it'), 'The stop was right: the spread took it.')
    await userEvent.click(form.getByRole('button', { name: 'Write it' }))
    await waitFor(() => expect(written).toEqual([expect.objectContaining({ answers: 'n0a1b2c3d', about: LIVE_RULE.strategy, causes: ['stop_tight'] })]))
    expect(await screen.findByText('Answered')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Answer it' })).toHaveLength(1)
  })

  it('keeps what was written when it is refused', async () => {
    refusal = 'The market had no session that day'
    show()
    await userEvent.click(screen.getByRole('button', { name: 'Write a note' }))
    const form = within(await screen.findByRole('form', { name: 'A note of yours' }))
    await choose('Gap')
    await userEvent.type(form.getByLabelText('What shows it'), 'The gap filled.')
    await userEvent.click(form.getByRole('button', { name: 'Write it' }))
    expect(await form.findByText(/no session that day/)).toBeInTheDocument()
    expect(form.getByLabelText('What shows it')).toHaveValue('The gap filled.')
  })

  it('offers no note on a session of the lock box', async () => {
    notes = []
    show(true)
    expect(await screen.findByText(/never noted/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Write a note' })).not.toBeInTheDocument()
  })
})
