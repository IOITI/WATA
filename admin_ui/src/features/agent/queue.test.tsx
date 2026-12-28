import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeProvider, ToastProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryRouter, RouterProvider } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type { QueueItem, ResearchQueue, Session } from '@/lib/types'
import { WithTrail } from '@/test/WithTrail'

import { ResearchQueuePage } from './ResearchQueuePage'

const SESSION: Session = {
  authenticated: true, version: '0.97.0', timezone: 'Europe/Paris', actions_enabled: true, config_edit_enabled: true,
  backtests_enabled: true, totp_enabled: false, restart_required: false,
}

function item(id: string, title: string, extra: Partial<QueueItem> = {}): QueueItem {
  return {
    id, title, hypothesis: `${title}: the data can say no`, family: 'opens', rationale: null, criteria: [], motivated_by: [],
    by: 'operator', conversation_from: null, state: 'waiting', order: 1, created_at: '2026-11-20T10:00:00Z', updated_at: null,
    conversation: null, experiment: null, conclusion: null, ...extra,
  }
}

const QUEUE: ResearchQueue = {
  revision: 'rev1',
  items: [
    item('q00000001', 'Open block', { criteria: [{ figure: 'edge_t', bound: 'at_least', value: 2.6 }], motivated_by: ['2026-11-11'] }),
    item('q00000002', 'Late entries', { order: 2 }),
    item('q00000003', 'Gap fill', { by: 'agent:20261120-180000-abcdef', family: 'gaps', order: 0 }),
    item('q00000005', 'A stop by volatility', { by: 'claude:claude-mac', conversation_from: '20261222-080000-abcdef', order: 0 }),
    item('q00000004', 'Slower line', { state: 'done', experiment: 'a4b020', conversation: '20261119-220000-bbbbbb',
      conclusion: 'No edge on 22 days.', family: 'kernel-avg-vwap' }),
  ],
  tired: ['kernel-avg-vwap'],
  agent: true,
  autopilot: null,
  limits: { agent_waiting: 20, per_conversation: 3 },
}

let sent: { method: string; path: string; body: unknown }[] = []
// What a change waits for before it is answered, and whether it is refused: the queue changed meanwhile.
let answered: Promise<void> = Promise.resolve()
let refused = false

function serve() {
  sent = []
  answered = Promise.resolve()
  refused = false
  let revision = 1
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit = {}) => {
    const method = init.method ?? 'GET'
    const url = new URL(path, 'http://admin.test')
    const body = typeof init.body === 'string' ? JSON.parse(init.body) : undefined
    sent.push({ method, path: `${url.pathname}${url.search}`, body })
    if (url.pathname === '/api/agent') return json({ enabled: true })
    if (url.pathname === '/api/agent/queue' && method === 'GET') return json(QUEUE)
    if (url.pathname === '/api/agent/queue' && method === 'POST') return json({ revision: 'rev2', item: { ...QUEUE.items[0], ...(body as object) } }, 201)
    if (url.pathname.startsWith('/api/agent/queue/') && method === 'PATCH') {
      await answered
      if (refused) return json({ detail: 'The research queue changed since this page read it: read it again' }, 409)
      revision += 1
      return json({ revision: `rev${revision}`, item: QUEUE.items[0] })
    }
    return json({ detail: 'Not here' }, 404)
  }))
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createMemoryRouter(
    [{ path: '/agent/queue', element: <WithTrail><ResearchQueuePage /></WithTrail> }],
    { initialEntries: ['/agent/queue'] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <ToastProvider>
          <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
            <RouterProvider router={router} />
          </AuthContext.Provider>
        </ToastProvider>
      </ThemeProvider>
    </QueryClientProvider>,
  )
}

const patches = () => sent.filter((request) => request.method === 'PATCH')
const patched = (id: string) => patches().find((request) => request.path === `/api/agent/queue/${id}`)
/** The operator's hypotheses, as they are shown. */
const yours = () => within(screen.getByRole('list', { name: 'Yours, in the order they are tried' })).getAllByRole('listitem')
  .map((row) => within(row).getByText(/^(Open block|Late entries)$/).textContent)
/** The grip of one of theirs, with the focus: its keys move it. */
const take = async (title: string) => {
  const grip = await screen.findByRole('button', { name: `Move ${title}` })
  act(() => grip.focus())
}

describe('the research queue page', () => {
  beforeEach(() => serve())
  afterEach(() => vi.unstubAllGlobals())

  it('lists what waits in the order the autopilot takes it, and says when there is no autopilot yet', async () => {
    renderPage()

    // The operator's, put in order by hand, then those research tasks left: one list to read, numbered on.
    const waiting = await screen.findByRole('group', { name: 'Waiting, in the order they are tried' })
    const rows = within(waiting).getAllByRole('listitem')
    expect(rows.map((row) => within(row).getByText(/^(Open block|Late entries|Gap fill|A stop by volatility)$/).textContent))
      .toEqual(['Open block', 'Late entries', 'Gap fill', 'A stop by volatility'])
    expect(rows.map((row) => within(row).getByText(/^\d$/).textContent)).toEqual(['1', '2', '3', '4'])
    expect(within(rows[0]).getByText(/must show: edge t at least 2\.6/)).toBeInTheDocument()
    expect(within(rows[2]).getByRole('link', { name: 'a research task' })).toHaveAttribute('href', '/agent/20261120-180000-abcdef')
    // Left by Claude, from outside WATA, at the end of a task of its own.
    expect(within(rows[3]).getByText(/Left by Claude \(claude-mac\) in/)).toBeInTheDocument()
    expect(within(rows[3]).getByRole('link', { name: 'a research task' })).toHaveAttribute('href', '/agent/20261222-080000-abcdef')
    expect(screen.getByText(/No research autopilot yet/)).toBeInTheDocument()
    expect(screen.getByText(/these families wait behind the others: kernel-avg-vwap/)).toBeInTheDocument()
    expect(screen.getByText('No edge on 22 days.')).toBeInTheDocument()
  })

  it('moves the operator’s hypotheses among theirs and takes a task’s as theirs, from the revision read', async () => {
    const user = userEvent.setup()
    renderPage()

    await take('Late entries')
    await user.keyboard('{ArrowUp}')
    await waitFor(() => expect(patched('q00000002')?.body).toEqual({ move: 0, revision: 'rev1' }))
    // The tasks' stand in their own order: nothing takes them.
    expect(screen.queryByRole('button', { name: 'Move Gap fill' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Take Gap fill as yours' }))
    await waitFor(() => expect(patched('q00000003')?.body).toEqual({ move: 2, revision: 'rev1' }))
  })

  it('holds the order given while it is sent, and sends a second move after it, from the revision it gives', async () => {
    const user = userEvent.setup()
    let answer = () => {}
    answered = new Promise((done) => { answer = done })
    renderPage()

    await take('Late entries')
    await user.keyboard('{ArrowUp}')
    expect(yours()).toEqual(['Late entries', 'Open block'])
    // Its grip keeps the focus: the next key moves it again.
    await user.keyboard('{ArrowDown}')
    expect(yours()).toEqual(['Open block', 'Late entries'])
    expect(patches()).toHaveLength(1)

    answer()
    await waitFor(() => expect(patches().map(({ path, body }) => [path, body])).toEqual([
      ['/api/agent/queue/q00000002', { move: 0, revision: 'rev1' }],
      ['/api/agent/queue/q00000001', { move: 0, revision: 'rev2' }],
    ]))
  })

  it('says a move refused, the queue having changed meanwhile, and makes none of those after it', async () => {
    const user = userEvent.setup()
    let answer = () => {}
    answered = new Promise((done) => { answer = done })
    refused = true
    renderPage()

    await take('Late entries')
    await user.keyboard('{ArrowUp}{ArrowDown}{ArrowUp}')
    answer()
    expect(await screen.findByText('The research queue changed since this page read it: read it again.')).toBeInTheDocument()
    await waitFor(() => expect(yours()).toEqual(['Open block', 'Late entries']))
    expect(patches()).toHaveLength(1)
  })

  it('drops a hypothesis once its Undo is over, and not before', async () => {
    const user = userEvent.setup()
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Drop Gap fill' }))
    await waitFor(() => expect(screen.queryByText('Gap fill')).toBeNull())
    await user.click(await screen.findByRole('button', { name: /Undo/ }))
    expect(await screen.findByText('Gap fill')).toBeInTheDocument()
    expect(patches()).toEqual([])

    await user.click(screen.getByRole('button', { name: 'Drop Gap fill' }))
    await user.click(await screen.findByRole('button', { name: 'Close notification' }))
    await waitFor(() => expect(patched('q00000003')?.body).toEqual({ state: 'dropped', revision: 'rev1' }))
    expect(patches()).toHaveLength(1)
  })

  it('files a hypothesis of the operator’s', async () => {
    const user = userEvent.setup()
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'New hypothesis' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('button', { name: 'File it' })).toBeDisabled()
    await user.type(within(dialog).getByLabelText('Title'), 'No entry before 09:40')
    await user.type(within(dialog).getByLabelText('The hypothesis'), 'Entries of the first ten minutes lose')
    await user.type(within(dialog).getByLabelText('Family of ideas'), 'opens')
    await user.type(within(dialog).getByLabelText('The days it came from (optional)'), '2026-11-11, 2026-11-12')
    await user.click(within(dialog).getByRole('button', { name: 'File it' }))

    await waitFor(() => expect(sent.find((request) => request.method === 'POST')?.body).toEqual({
      title: 'No entry before 09:40', hypothesis: 'Entries of the first ten minutes lose', family: 'opens', rationale: null,
      motivated_by: ['2026-11-11', '2026-11-12'],
    }))
  })
})
